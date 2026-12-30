package edit

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/istu-pro-dev/timetable/backend/internal/engine/move"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DraftEvaluation compares placements and constraint penalties before and after a proposed edit without saving it.
type DraftEvaluation struct {
	Valid           bool        `json:"valid"`
	ScenarioID      int64       `json:"scenario_id"`
	ScheduleID      int64       `json:"schedule_id"`
	BaseVersionID   int64       `json:"base_version_id"`
	Revision        int64       `json:"revision"`
	LayerRevision   int64       `json:"layer_revision"`
	Before          []Placement `json:"before"`
	After           []Placement `json:"after"`
	Evaluation      Evaluation  `json:"evaluation"`
	BeforePenalty   float64     `json:"before_soft_penalty"`
	AfterPenalty    float64     `json:"after_soft_penalty"`
	IncrementalSoft float64     `json:"incremental_soft_delta_weighted"`
}

// WeightsForSchedule reconstructs the saved schedule's effective criterion
// weights, including compatibility with snapshots before subgroup gaps.
func WeightsForSchedule(row db.Schedule) soft.Weights {
	w := soft.DefaultWeights()
	if len(row.WeightsSnapshot) == 0 {
		return w
	}
	var saved map[string]float64
	if json.Unmarshal(row.WeightsSnapshot, &saved) != nil {
		return w
	}
	if _, exists := saved[soft.SubgroupGaps.Key()]; !exists {
		w[soft.SubgroupGaps] = 0
	}
	for key, value := range saved {
		if criterion, ok := soft.ParseCriterion(key); ok && !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 {
			w[criterion] = value
		}
	}
	return w
}

// EvaluateDraft evaluates the same merge and hard/soft rules as MoveDraft.
// It uses a read-only consistent transaction and never creates a draft,
// checkpoint, audit entry, or new schedule. A modeled hard conflict is
// returned as a successful evaluation with Valid=false, not persisted.
func (s *Service) EvaluateDraft(ctx context.Context, owner, scenarioID, scheduleID, revision, layerRevision int64, changes []Change) (out DraftEvaluation, resultErr error) {
	if len(changes) == 0 || len(changes) > 64 {
		return out, ErrInvalidChange
	}
	tx, err := s.st.Pool().BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer func() {
		if err := tx.Rollback(context.Background()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	var scenarioDataset int64
	var activeDataset, parent pgtype.Int8
	var currentVersion, currentLayerRevision int64
	var activeJob *string
	err = tx.QueryRow(ctx, `SELECT sc.dataset_version_id,ad.dataset_version_id,st.parent_schedule_id,
			st.current_version_id,st.revision,st.active_job_id
		FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id
		LEFT JOIN active_dataset ad ON ad.singleton WHERE sc.owner_id=$1 AND sc.id=$2`,
		owner, scenarioID).Scan(&scenarioDataset, &activeDataset, &parent, &currentVersion, &currentLayerRevision, &activeJob)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (!parent.Valid || parent.Int64 != scheduleID) {
		return out, ErrDraftNotFound
	}
	if err != nil {
		return out, err
	}
	if !activeDataset.Valid || scenarioDataset != activeDataset.Int64 {
		return out, store.ErrDatasetChanged
	}
	if activeJob != nil || currentLayerRevision != layerRevision {
		return out, ErrDraftConflict
	}

	var draftRevision, draftBaseVersion, draftSchedule int64
	var existing []Change
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT revision,base_version_id,base_schedule_id,changes
		FROM planning_drafts WHERE scenario_id=$1`, scenarioID).Scan(&draftRevision, &draftBaseVersion, &draftSchedule, &raw)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if revision != 0 {
			return out, ErrDraftConflict
		}
	case err != nil:
		return out, err
	default:
		if draftRevision != revision {
			return out, ErrDraftConflict
		}
		if draftBaseVersion != currentVersion || draftSchedule != scheduleID {
			return out, ErrDraftStale
		}
		if err := json.Unmarshal(raw, &existing); err != nil {
			return out, err
		}
	}
	row, base, _, err := store.ReadScheduleSnapshot(ctx, db.New(tx), activeDataset, scheduleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrDraftNotFound
	}
	if err != nil {
		return out, err
	}
	if row.Archived || row.DatasetVersionID != activeDataset {
		return out, store.ErrDatasetChanged
	}
	service := New(s.st, s.policy, WeightsForSchedule(row))
	current := base.Clone()
	if len(existing) != 0 {
		original, err := toMove(base.P, base, existing)
		if err != nil {
			return out, ErrDraftStale
		}
		if _, err := move.Apply(current, original); err != nil {
			return out, ErrDraftStale
		}
	}
	candidate := mergeChanges(existing, changes)
	evaluation, proposed, err := service.evaluate(base.P, base, candidate)
	if err != nil {
		return out, err
	}
	next := base.Clone()
	if _, err := move.Apply(next, proposed); err != nil {
		return out, err
	}
	metric := soft.New(base.P)
	before, after := metric.Full(current).Total(service.weights), metric.Full(next).Total(service.weights)
	return DraftEvaluation{
		Valid: evaluation.Blocking == 0, ScenarioID: scenarioID, ScheduleID: scheduleID,
		BaseVersionID: currentVersion, Revision: draftRevision, LayerRevision: currentLayerRevision,
		Before: snapshot(base.P, current, proposed.Lessons()), After: snapshot(base.P, next, proposed.Lessons()),
		Evaluation: evaluation, BeforePenalty: before, AfterPenalty: after, IncrementalSoft: after - before,
	}, nil
}
