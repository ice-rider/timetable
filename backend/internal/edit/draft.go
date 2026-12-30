package edit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/move"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Draft operations distinguish unavailable drafts, revision conflicts, exhausted history, and stale bases.
var (
	ErrDraftNotFound = errors.New("schedule draft not found")
	ErrDraftConflict = errors.New("draft revision changed")
	ErrDraftNoUndo   = errors.New("nothing to undo")
	ErrDraftNoRedo   = errors.New("nothing to redo")
	ErrDraftStale    = errors.New("draft base version is no longer current")
)

// Draft is a mutable branch-local working copy. Changes are relative to BaseScheduleID;
// revision changes on every operation so stale tabs cannot overwrite the draft.
type Draft struct {
	MissingDiagnostics *hard.MissingDiagnostic `json:"missing_diagnostics,omitempty"`
	ScenarioID         int64                   `json:"scenario_id"`
	BaseVersionID      int64                   `json:"base_version_id"`
	BaseScheduleID     int64                   `json:"base_schedule_id"`
	Revision           int64                   `json:"revision"`
	Changes            []Change                `json:"changes"`
	CanUndo            bool                    `json:"can_undo"`
	CanRedo            bool                    `json:"can_redo"`
	Stale              bool                    `json:"stale"`
}

type draftRecord struct {
	baseVersionID          int64
	baseScheduleID         int64
	revision               int64
	changes                []Change
	operations             [][]Change
	cursor                 int
	materializedScheduleID int64
}

// ReadDraft returns the owner's changes relative to the base schedule, or an empty draft if none were saved.
func (s *Service) ReadDraft(ctx context.Context, owner, scheduleID int64) (Draft, error) {
	var out Draft
	err := s.st.InTx(ctx, func(q *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY"); err != nil {
			return err
		}
		var scenarioID, currentVersion int64
		var stale bool
		err := tx.QueryRow(ctx, `SELECT sc.id,st.current_version_id,sc.dataset_version_id IS DISTINCT FROM ad.dataset_version_id
			FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id
			JOIN schedules sch ON sch.id=$2 LEFT JOIN active_dataset ad ON ad.singleton
			WHERE sc.owner_id=$1 AND sc.dataset_version_id=sch.dataset_version_id AND st.parent_schedule_id=sch.id`, owner, scheduleID).Scan(&scenarioID, &currentVersion, &stale)
		if err != nil {
			return err
		}
		record, err := readDraft(ctx, tx, scenarioID, false)
		if errors.Is(err, pgx.ErrNoRows) {
			out = Draft{ScenarioID: scenarioID, BaseVersionID: currentVersion, BaseScheduleID: scheduleID, Changes: []Change{}, Stale: stale}
			return s.attachDraftMissing(ctx, q, tx, &out, 0)
		}
		if err != nil {
			return err
		}
		out = record.view(scenarioID)
		out.Stale = stale
		return s.attachDraftMissing(ctx, q, tx, &out, record.materializedScheduleID)
	})
	return out, mapDraftError(err)
}

// ReadScenarioDraft exposes the owner's current draft, including a draft whose dataset is no longer active.
func (s *Service) ReadScenarioDraft(ctx context.Context, owner, scenarioID int64) (Draft, error) {
	var out Draft
	err := s.st.InTx(ctx, func(q *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY"); err != nil {
			return err
		}
		var parentScheduleID pgtype.Int8
		var scenarioDataset pgtype.Int8
		var activeDataset pgtype.Int8
		var versionID int64
		err := tx.QueryRow(ctx, `SELECT st.parent_schedule_id,st.current_version_id,sc.dataset_version_id,ad.dataset_version_id
			FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id
			LEFT JOIN active_dataset ad ON ad.singleton WHERE sc.id=$1 AND sc.owner_id=$2`, scenarioID, owner).Scan(&parentScheduleID, &versionID, &scenarioDataset, &activeDataset)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		baseScheduleID := int64(0)
		if parentScheduleID.Valid {
			baseScheduleID = parentScheduleID.Int64
		}
		record, err := readDraft(ctx, tx, scenarioID, false)
		if errors.Is(err, pgx.ErrNoRows) {
			out = Draft{ScenarioID: scenarioID, BaseVersionID: versionID, BaseScheduleID: baseScheduleID, Changes: []Change{}, Stale: !scenarioDataset.Valid || !activeDataset.Valid || scenarioDataset.Int64 != activeDataset.Int64}
			return s.attachDraftMissing(ctx, q, tx, &out, 0)
		}
		if err != nil {
			return err
		}
		var baseDataset pgtype.Int8
		if err := tx.QueryRow(ctx, `SELECT dataset_version_id FROM schedules WHERE id=$1`, record.baseScheduleID).Scan(&baseDataset); err != nil {
			return err
		}
		if !scenarioDataset.Valid || !baseDataset.Valid || scenarioDataset.Int64 != baseDataset.Int64 {
			return ErrDraftStale
		}
		out = record.view(scenarioID)
		out.Stale = !activeDataset.Valid || scenarioDataset.Int64 != activeDataset.Int64 || record.baseVersionID != versionID || !parentScheduleID.Valid || record.baseScheduleID != parentScheduleID.Int64
		return s.attachDraftMissing(ctx, q, tx, &out, record.materializedScheduleID)
	})
	return out, mapDraftError(err)
}

// Computes against the version bound to this authorized draft read, never
// the current run or a different scenario's schedule. Old unbound/nonsemester
// drafts retain their existing metadata response without a diagnostic.
func (s *Service) attachDraftMissing(ctx context.Context, q *db.Queries, tx pgx.Tx, out *Draft, materialized int64) error {
	if out.BaseScheduleID <= 0 {
		return nil
	}
	row, err := q.GetSchedule(ctx, out.BaseScheduleID)
	if err != nil || !row.DatasetVersionID.Valid || len(row.TeachingCalendar) == 0 {
		return err
	}
	var active pgtype.Int8
	if e := tx.QueryRow(ctx, "SELECT dataset_version_id FROM active_dataset WHERE singleton").Scan(&active); e != nil {
		return e
	}
	_, snap, _, err := store.ReadScheduleSnapshot(ctx, q, active, out.BaseScheduleID)
	if errors.Is(err, store.ErrDatasetChanged) {
		return nil
	}
	if err != nil {
		return err
	}
	if materialized > 0 {
		snap, err = store.LoadSchedule(ctx, q, snap.P, materialized)
		if err != nil {
			return err
		}
	} else if len(out.Changes) > 0 {
		_, m, e := s.evaluate(snap.P, snap, out.Changes)
		if e != nil {
			return e
		}
		if _, e = move.Apply(snap, m); e != nil {
			return e
		}
	}
	var layer engine.StudyFormLayer
	if out.BaseVersionID > 0 {
		var l pgtype.Text
		e := tx.QueryRow(ctx, "SELECT layer FROM planning_versions WHERE id=$1", out.BaseVersionID).Scan(&l)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if l.Valid {
			layer = engine.StudyFormLayer(l.String)
		}
	}
	if forms, e := layer.Forms(); e == nil {
		snap, err = engine.FilterScheduleStudyForms(snap, forms...)
		if err != nil {
			return err
		}
	}
	// The saved solver's reason says nothing about a manually modified state.
	out.MissingDiagnostics = hard.ExplainMissingHours(snap, layer, false)
	return nil
}

// MoveDraft appends one move operation after validating the complete proposed state against
// the immutable base schedule with the same evaluator used by immediate schedule moves.
func (s *Service) MoveDraft(ctx context.Context, owner, scheduleID, expectedRevision int64, changes []Change, actors ...store.Actor) (Draft, Evaluation, error) {
	if len(changes) == 0 {
		return Draft{}, Evaluation{}, ErrInvalidChange
	}
	p, activeVersion, err := s.st.LoadActiveProblem(ctx)
	if err != nil {
		return Draft{}, Evaluation{}, err
	}
	var out Draft
	var ev Evaluation
	err = s.st.InTx(ctx, func(q *db.Queries, tx pgx.Tx) error {
		var currentDataset pgtype.Int8
		if err := tx.QueryRow(ctx, `SELECT dataset_version_id FROM active_dataset WHERE singleton`).Scan(&currentDataset); err != nil {
			return err
		}
		if !currentDataset.Valid || !activeVersion.Valid || currentDataset.Int64 != activeVersion.Int64 {
			return store.ErrDatasetChanged
		}
		scenarioID, currentVersion, layerRevision, err := draftOwner(ctx, tx, owner, scheduleID, true)
		if err != nil {
			return err
		}
		record, readErr := readDraft(ctx, tx, scenarioID, true)
		if errors.Is(readErr, pgx.ErrNoRows) {
			if expectedRevision != 0 {
				return ErrDraftConflict
			}
			record = draftRecord{baseVersionID: currentVersion, baseScheduleID: scheduleID}
		} else if readErr != nil {
			return readErr
		}
		if record.revision != expectedRevision {
			return ErrDraftConflict
		}
		if record.baseVersionID != currentVersion || record.baseScheduleID != scheduleID {
			return ErrDraftStale
		}
		candidate := mergeChanges(record.changes, changes)
		baseSchedule, err := store.LoadSchedule(ctx, q, p, scheduleID)
		if err != nil {
			return err
		}
		var m move.Move
		ev, m, err = s.evaluate(p, baseSchedule, candidate)
		if err != nil {
			return err
		}
		if ev.Blocking > 0 {
			return ErrHardViolations
		}
		affected := m.Lessons()
		var previous []Placement
		if record.materializedScheduleID > 0 {
			working, err := store.LoadSchedule(ctx, q, p, record.materializedScheduleID)
			if err != nil {
				return err
			}
			previous = snapshot(p, working, affected)
		} else if len(record.changes) == 0 {
			previous = snapshot(p, baseSchedule, affected)
		}
		if _, err := move.Apply(baseSchedule, m); err != nil {
			return err
		}
		details := map[string]any{"changes": changes, "previous_revision": expectedRevision}
		if previous != nil {
			diff, total := placementDiff(previous, snapshot(p, baseSchedule, affected))
			details["placement_diff"], details["change_count"] = diff, total
		}
		baseRow, err := q.GetSchedule(ctx, scheduleID)
		if err != nil {
			return err
		}
		materializedID, err := persistDraftSchedule(ctx, q, tx, baseRow, record.materializedScheduleID, p, baseSchedule, true)
		if err != nil {
			return err
		}
		record.operations = append(record.operations[:record.cursor], cloneChanges(candidate))
		record.cursor++
		record.changes = candidate
		record.revision++
		record.materializedScheduleID = materializedID
		if _, err := tx.Exec(ctx, `INSERT INTO planning_drafts (scenario_id,base_version_id,base_schedule_id,revision,changes,operations,cursor)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (scenario_id) DO UPDATE SET base_version_id=EXCLUDED.base_version_id,base_schedule_id=EXCLUDED.base_schedule_id,
			revision=EXCLUDED.revision,changes=EXCLUDED.changes,operations=EXCLUDED.operations,cursor=EXCLUDED.cursor`,
			scenarioID, record.baseVersionID, scheduleID, record.revision, mustJSON(candidate), mustJSON(record.operations), record.cursor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE planning_drafts SET materialized_schedule_id=$2 WHERE scenario_id=$1`, scenarioID, nullableScheduleID(materializedID)); err != nil {
			return err
		}
		if tag, err := tx.Exec(ctx, `UPDATE planning_layer_state SET revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND revision=$2 AND active_job_id IS NULL AND current_version_id=$3`, scenarioID, layerRevision, currentVersion); err != nil {
			return err
		} else if tag.RowsAffected() != 1 {
			return ErrDraftConflict
		}
		out = record.view(scenarioID)
		return store.AppendRunEvent(ctx, tx, firstDraftActor(actors), store.RunEvent{
			Kind: "draft_move", ScenarioID: scenarioID, BeforeScheduleID: scheduleID,
			BeforeVersionID: currentVersion, DraftRevision: record.revision,
			Details: details,
		})
	})
	return out, ev, mapDraftError(err)
}

// UndoDraft moves the draft history back one operation if its revision still matches.
func (s *Service) UndoDraft(ctx context.Context, owner, scheduleID, expectedRevision int64, actors ...store.Actor) (Draft, error) {
	return s.stepDraft(ctx, owner, scheduleID, expectedRevision, -1, actors...)
}

// RedoDraft reapplies the next undone operation if the draft revision still matches.
func (s *Service) RedoDraft(ctx context.Context, owner, scheduleID, expectedRevision int64, actors ...store.Actor) (Draft, error) {
	return s.stepDraft(ctx, owner, scheduleID, expectedRevision, 1, actors...)
}

func (s *Service) stepDraft(ctx context.Context, owner, scheduleID, expectedRevision int64, direction int, actors ...store.Actor) (Draft, error) {
	p, _, err := s.st.LoadActiveProblem(ctx)
	if err != nil {
		return Draft{}, err
	}
	var out Draft
	err = s.st.InTx(ctx, func(q *db.Queries, tx pgx.Tx) error {
		scenarioID, currentVersion, layerRevision, err := draftOwner(ctx, tx, owner, scheduleID, true)
		if err != nil {
			return err
		}
		record, err := readDraft(ctx, tx, scenarioID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		if record.revision != expectedRevision {
			return ErrDraftConflict
		}
		if record.baseVersionID != currentVersion || record.baseScheduleID != scheduleID {
			return ErrDraftStale
		}
		record.cursor += direction
		if record.cursor < 0 {
			return ErrDraftNoUndo
		}
		if record.cursor > len(record.operations) {
			return ErrDraftNoRedo
		}
		record.changes = []Change{}
		if record.cursor > 0 {
			record.changes = cloneChanges(record.operations[record.cursor-1])
		}
		baseSchedule, err := store.LoadSchedule(ctx, q, p, scheduleID)
		if err != nil {
			return err
		}
		if len(record.changes) > 0 {
			ev, m, err := s.evaluate(p, baseSchedule, record.changes)
			if err != nil {
				return err
			}
			if ev.Blocking > 0 {
				return ErrHardViolations
			}
			if _, err := move.Apply(baseSchedule, m); err != nil {
				return err
			}
		}
		baseRow, err := q.GetSchedule(ctx, scheduleID)
		if err != nil {
			return err
		}
		materializedID, err := persistDraftSchedule(ctx, q, tx, baseRow, record.materializedScheduleID, p, baseSchedule, len(record.changes) > 0)
		if err != nil {
			return err
		}
		record.materializedScheduleID = materializedID
		record.revision++
		if _, err := tx.Exec(ctx, `UPDATE planning_drafts SET revision=$2,changes=$3,cursor=$4,materialized_schedule_id=$5 WHERE scenario_id=$1`, scenarioID, record.revision, mustJSON(record.changes), record.cursor, nullableScheduleID(materializedID)); err != nil {
			return err
		}
		if tag, err := tx.Exec(ctx, `UPDATE planning_layer_state SET revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND revision=$2 AND active_job_id IS NULL AND current_version_id=$3`, scenarioID, layerRevision, currentVersion); err != nil {
			return err
		} else if tag.RowsAffected() != 1 {
			return ErrDraftConflict
		}
		out = record.view(scenarioID)
		kind := "draft_redo"
		if direction < 0 {
			kind = "draft_undo"
		}
		return store.AppendRunEvent(ctx, tx, firstDraftActor(actors), store.RunEvent{
			Kind: kind, ScenarioID: scenarioID, BeforeScheduleID: scheduleID,
			BeforeVersionID: currentVersion, DraftRevision: record.revision,
			Details: map[string]any{"previous_revision": expectedRevision, "change_count": len(record.changes)},
		})
	})
	return out, mapDraftError(err)
}

// RejectDraft discards the owner's draft for this schedule without changing the saved version.
func (s *Service) RejectDraft(ctx context.Context, owner, scheduleID, expectedRevision int64, actors ...store.Actor) error {
	return mapDraftError(s.st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		var scenarioID, currentVersion, layerRevision int64
		var stale bool
		target := scopedDraft(ctx)
		err := tx.QueryRow(ctx, `SELECT sc.id,st.current_version_id,st.revision,sc.dataset_version_id IS DISTINCT FROM ad.dataset_version_id
			FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id JOIN schedules sch ON sch.id=$2
			LEFT JOIN active_dataset ad ON ad.singleton WHERE sc.owner_id=$1 AND sc.dataset_version_id=sch.dataset_version_id
			AND st.parent_schedule_id=sch.id AND st.active_job_id IS NULL AND ($3::bigint=0 OR sc.id=$3)
			FOR UPDATE OF st`, owner, scheduleID, target.scenarioID).Scan(&scenarioID, &currentVersion, &layerRevision, &stale)
		if err != nil {
			return err
		}
		if err := target.check(layerRevision); err != nil {
			return err
		}
		record, err := readDraft(ctx, tx, scenarioID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if record.revision != expectedRevision {
			return ErrDraftConflict
		}
		if record.baseScheduleID != scheduleID || (!stale && record.baseVersionID != currentVersion) {
			return ErrDraftStale
		}
		if _, err := tx.Exec(ctx, `DELETE FROM planning_drafts WHERE scenario_id=$1`, scenarioID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE planning_layer_state SET revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND revision=$2 AND active_job_id IS NULL AND current_version_id=$3`, scenarioID, layerRevision, currentVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrDraftConflict
		}
		return store.AppendRunEvent(ctx, tx, firstDraftActor(actors), store.RunEvent{
			Kind: "draft_reject", ScenarioID: scenarioID, BeforeScheduleID: record.baseScheduleID,
			BeforeVersionID: record.baseVersionID, DraftRevision: record.revision,
			Details: map[string]any{"change_count": len(record.changes)},
		})
	}))
}

// RejectScenarioDraft explicitly removes the owner's draft without requiring its dataset to remain active.
func (s *Service) RejectScenarioDraft(ctx context.Context, owner, scenarioID, expectedRevision int64, actors ...store.Actor) error {
	return mapDraftError(s.st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		var currentVersion, layerRevision int64
		var scheduleID pgtype.Int8
		err := tx.QueryRow(ctx, `SELECT st.current_version_id,st.revision,st.parent_schedule_id
			FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id
			WHERE sc.id=$1 AND sc.owner_id=$2 AND st.active_job_id IS NULL FOR UPDATE OF st`, scenarioID, owner).Scan(&currentVersion, &layerRevision, &scheduleID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		record, err := readDraft(ctx, tx, scenarioID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if record.revision != expectedRevision {
			return ErrDraftConflict
		}
		var scenarioDataset, baseDataset pgtype.Int8
		if err := tx.QueryRow(ctx, `SELECT sc.dataset_version_id,sch.dataset_version_id FROM planning_scenarios sc JOIN schedules sch ON sch.id=$2 WHERE sc.id=$1`, scenarioID, record.baseScheduleID).Scan(&scenarioDataset, &baseDataset); err != nil {
			return err
		}
		if !scenarioDataset.Valid || !baseDataset.Valid || scenarioDataset.Int64 != baseDataset.Int64 {
			return ErrDraftStale
		}
		if _, err := tx.Exec(ctx, `DELETE FROM planning_drafts WHERE scenario_id=$1`, scenarioID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE planning_layer_state SET revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND revision=$2 AND current_version_id=$3 AND active_job_id IS NULL`, scenarioID, layerRevision, currentVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrDraftConflict
		}
		return store.AppendRunEvent(ctx, tx, firstDraftActor(actors), store.RunEvent{
			Kind: "draft_reject", ScenarioID: scenarioID, BeforeScheduleID: record.baseScheduleID,
			BeforeVersionID: record.baseVersionID, DraftRevision: record.revision,
			Details: map[string]any{"change_count": len(record.changes)},
		})
	}))
}

// CommitDraft copies the immutable base schedule, applies the complete draft, and appends one
// manual version. Draft autosaves never create audit/history rows; this explicit action does.
func (s *Service) CommitDraft(ctx context.Context, actor store.Actor, owner, scheduleID, expectedRevision int64) (int64, int64, error) {
	p, activeVersion, err := s.st.LoadActiveProblem(ctx)
	if err != nil {
		return 0, 0, err
	}
	var newVersion, committedScheduleID int64
	_, err = s.st.WithAudit(ctx, actor, store.Change{Entity: "planning_version", Reason: "commit manual schedule draft"}, func(q *db.Queries, tx pgx.Tx, audit *store.Change) error {
		var scenarioID, currentVersion, layerRevision int64
		var currentLayer string
		var active *string
		var vucID pgtype.Int8
		var scenarioDataset, currentDataset pgtype.Int8
		target := scopedDraft(ctx)
		if err := tx.QueryRow(ctx, `SELECT sc.id,st.current_version_id,st.revision,st.current_layer,st.active_job_id,st.vuc_version_id,sc.dataset_version_id,ad.dataset_version_id
			FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id JOIN schedules sch ON sch.id=$2 JOIN active_dataset ad ON ad.singleton AND ad.dataset_version_id=sc.dataset_version_id
			WHERE sc.owner_id=$1 AND sc.dataset_version_id=sch.dataset_version_id AND st.parent_schedule_id=sch.id AND ($3::bigint=0 OR sc.id=$3)
			FOR UPDATE OF st`, owner, scheduleID, target.scenarioID).Scan(&scenarioID, &currentVersion, &layerRevision, &currentLayer, &active, &vucID, &scenarioDataset, &currentDataset); err != nil {
			return err
		}
		if err := target.check(layerRevision); err != nil {
			return err
		}
		if !activeVersion.Valid || !scenarioDataset.Valid || !currentDataset.Valid || activeVersion.Int64 != currentDataset.Int64 || scenarioDataset.Int64 != currentDataset.Int64 {
			return store.ErrDatasetChanged
		}
		if active != nil {
			return ErrDraftConflict
		}
		record, err := readDraft(ctx, tx, scenarioID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		if record.revision != expectedRevision {
			return ErrDraftConflict
		}
		if record.baseVersionID != currentVersion || record.baseScheduleID != scheduleID {
			return ErrDraftStale
		}
		if len(record.changes) == 0 {
			return ErrDraftNotFound
		}
		row, err := q.GetSchedule(ctx, scheduleID)
		if err != nil {
			return err
		}
		sch, err := store.LoadSchedule(ctx, q, p, scheduleID)
		if err != nil {
			return err
		}
		ev, m, err := s.evaluate(p, sch, record.changes)
		if err != nil {
			return err
		}
		if ev.Blocking > 0 {
			return ErrHardViolations
		}
		indices := make([]int32, len(p.Lessons))
		for i := range p.Lessons {
			indices[i] = int32(i)
		}
		before := snapshot(p, sch, indices)
		if _, err := move.Apply(sch, m); err != nil {
			return err
		}
		after := snapshot(p, sch, indices)
		newScheduleID := int64(0)
		if record.materializedScheduleID != 0 {
			materialized, err := store.LoadSchedule(ctx, q, p, record.materializedScheduleID)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(snapshot(p, materialized, indices), after) {
				return ErrDraftConflict
			}
			if tag, err := tx.Exec(ctx, `UPDATE schedules SET hidden_draft=false,name=$2 WHERE id=$1 AND hidden_draft`, record.materializedScheduleID, row.Name+" · ручная правка"); err != nil {
				return err
			} else if tag.RowsAffected() != 1 {
				return ErrDraftConflict
			}
			committedScheduleID = record.materializedScheduleID
			newScheduleID = record.materializedScheduleID
			if err := store.CopyScheduleHistoryPreferences(ctx, tx, scheduleID, newScheduleID); err != nil {
				return err
			}
		} else {
			newSchedule, err := q.CreateSchedule(ctx, row.Name+" · ручная правка")
			if err != nil {
				return err
			}
			committedScheduleID = newSchedule.ID
			newScheduleID = newSchedule.ID
			if err := store.CopyScheduleHistoryPreferences(ctx, tx, scheduleID, newSchedule.ID); err != nil {
				return err
			}
			if err := q.UpdateScheduleWeights(ctx, db.UpdateScheduleWeightsParams{ID: newSchedule.ID, WeightProfileID: row.WeightProfileID, WeightsSnapshot: row.WeightsSnapshot}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE schedules SET teaching_calendar=$2,dataset_version_id=$3 WHERE id=$1`, newSchedule.ID, row.TeachingCalendar, row.DatasetVersionID); err != nil {
				return err
			}
			if err := write(ctx, q, newSchedule.ID, after); err != nil {
				return err
			}
		}
		layer := engine.StudyFormLayer(currentLayer)
		if currentLayer == "complete" {
			layer = engine.LayerAllForms
		}
		forms, err := layer.Forms()
		if err != nil {
			return err
		}
		layerProblem, err := engine.FilterStudyForms(p, forms...)
		if err != nil {
			return err
		}
		layerSchedule, err := store.LoadSchedule(ctx, q, layerProblem, newScheduleID)
		if err != nil {
			return err
		}
		violations := hard.Check(layerSchedule, nil)
		hardOnes, _ := hard.Split(violations)
		remaining := hard.OutstandingLessonIDs(layerSchedule)
		complete := len(hardOnes) == 0 && len(remaining) == 0 && (layerSchedule.Semester == nil || layerSchedule.Semester.CalendarsConfirmed(layerProblem) && !layerSchedule.Semester.ReviewRequired)
		warnings := []string{}
		if !complete {
			warnings = append(warnings, "manual draft is incomplete or has hard conflicts")
		}
		var remainingJSON, warningsJSON []byte
		remainingJSON, _ = json.Marshal(remaining)
		warningsJSON, _ = json.Marshal(warnings)
		if err := tx.QueryRow(ctx, `INSERT INTO planning_versions (scenario_id,parent_id,kind,layer,schedule_id,vuc_version_id,remaining_lesson_ids,warnings,complete) VALUES ($1,$2,'manual',$3,$4,$5,$6,$7,$8) RETURNING id`, scenarioID, currentVersion, string(layer), newScheduleID, vucID, remainingJSON, warningsJSON, complete).Scan(&newVersion); err != nil {
			return err
		}
		if tag, err := tx.Exec(ctx, `UPDATE planning_layer_state SET current_version_id=$2,parent_schedule_id=$3,revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND current_version_id=$4 AND revision=$5 AND active_job_id IS NULL`, scenarioID, newVersion, newScheduleID, currentVersion, layerRevision); err != nil {
			return err
		} else if tag.RowsAffected() != 1 {
			return ErrDraftConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE planning_drafts SET materialized_schedule_id=NULL WHERE scenario_id=$1`, scenarioID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM planning_drafts WHERE scenario_id=$1`, scenarioID); err != nil {
			return err
		}
		audit.EntityID = fmt.Sprint(newVersion)
		audit.Before = before
		audit.After = after
		diff, total := placementDiff(before, after)
		audit.Diff = map[string]any{"base_version_id": currentVersion, "base_schedule_id": scheduleID, "schedule_id": newScheduleID, "draft_revision": record.revision, "change_count": total, "placement_diff": diff, "blocking": ev.Blocking}
		return nil
	})
	return newVersion, committedScheduleID, mapDraftError(err)
}

func draftOwner(ctx context.Context, tx pgx.Tx, owner, scheduleID int64, lock bool) (scenarioID, currentVersion, revision int64, err error) {
	target := scopedDraft(ctx)
	query := `SELECT sc.id,st.current_version_id,st.revision FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id JOIN schedules sch ON sch.id=$2 JOIN active_dataset ad ON ad.singleton AND ad.dataset_version_id=sc.dataset_version_id
		WHERE sc.owner_id=$1 AND sc.dataset_version_id=sch.dataset_version_id AND st.parent_schedule_id=sch.id AND st.active_job_id IS NULL
			AND ($3::bigint=0 OR sc.id=$3)`
	if lock {
		query += ` FOR UPDATE OF st`
	}
	err = tx.QueryRow(ctx, query, owner, scheduleID, target.scenarioID).Scan(&scenarioID, &currentVersion, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrDraftNotFound
	}
	if err == nil {
		err = target.check(revision)
	}
	return
}
func readDraft(ctx context.Context, tx pgx.Tx, scenarioID int64, lock bool) (draftRecord, error) {
	var r draftRecord
	var changes, ops []byte
	var materializedID pgtype.Int8
	query := `SELECT base_version_id,base_schedule_id,revision,changes,operations,cursor,materialized_schedule_id FROM planning_drafts WHERE scenario_id=$1`
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, query, scenarioID).Scan(&r.baseVersionID, &r.baseScheduleID, &r.revision, &changes, &ops, &r.cursor, &materializedID)
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(changes, &r.changes); err != nil {
		return r, err
	}
	if err = json.Unmarshal(ops, &r.operations); err != nil {
		return r, err
	}
	if materializedID.Valid {
		r.materializedScheduleID = materializedID.Int64
	}
	return r, nil
}

func nullableScheduleID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func persistDraftSchedule(ctx context.Context, q *db.Queries, tx pgx.Tx, base db.Schedule, existingID int64, p *engine.Problem, sch *engine.Schedule, hasChanges bool) (int64, error) {
	if !hasChanges {
		if existingID != 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM schedules WHERE id=$1 AND hidden_draft`, existingID); err != nil {
				return 0, err
			}
		}
		return 0, nil
	}
	indices := make([]int32, len(p.Lessons))
	for i := range p.Lessons {
		indices[i] = int32(i)
	}
	if existingID == 0 {
		created, err := q.CreateSchedule(ctx, base.Name+" · черновик")
		if err != nil {
			return 0, err
		}
		existingID = created.ID
		if err := store.CopyScheduleHistoryPreferences(ctx, tx, base.ID, existingID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE schedules SET hidden_draft=true,teaching_calendar=$2,dataset_version_id=$3,weight_profile_id=$4,weights_snapshot=$5 WHERE id=$1`,
		existingID, base.TeachingCalendar, base.DatasetVersionID, base.WeightProfileID, base.WeightsSnapshot); err != nil {
		return 0, err
	}
	if err := write(ctx, q, existingID, snapshot(p, sch, indices)); err != nil {
		return 0, err
	}
	return existingID, nil
}
func (r draftRecord) view(scenario int64) Draft {
	return Draft{ScenarioID: scenario, BaseVersionID: r.baseVersionID, BaseScheduleID: r.baseScheduleID, Revision: r.revision, Changes: cloneChanges(r.changes), CanUndo: r.cursor > 0, CanRedo: r.cursor < len(r.operations)}
}
func mergeChanges(current, incoming []Change) []Change {
	out := cloneChanges(current)
	for _, next := range incoming {
		found := false
		for i := range out {
			if out[i].Lesson == next.Lesson {
				out[i] = next
				found = true
				break
			}
		}
		if !found {
			out = append(out, next)
		}
	}
	return out
}
func cloneChanges(in []Change) []Change { return append([]Change(nil), in...) }
func mustJSON(v any) []byte             { b, _ := json.Marshal(v); return b }
func mapDraftError(err error) error     { return err }

func firstDraftActor(actors []store.Actor) store.Actor {
	if len(actors) > 0 {
		return actors[0]
	}
	return store.Actor{}
}

// The two lists have exactly the same lesson order (snapshot of the same indices).
// Cap journal copies independently from the existing complete audit before/after.
func placementDiff(before, after []Placement) ([]map[string]Placement, int) {
	const capEntries = 64
	out := make([]map[string]Placement, 0)
	total := 0
	for i := range before {
		if reflect.DeepEqual(before[i], after[i]) {
			continue
		}
		total++
		if len(out) < capEntries {
			out = append(out, map[string]Placement{"before": before[i], "after": after[i]})
		}
	}
	return out, total
}
