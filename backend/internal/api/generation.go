package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/stageb"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

const (
	maxGenerationJobs    = 8
	maxGenerationSeconds = math.MaxInt32 // schedule_jobs.budget_seconds is PostgreSQL integer
)

var errJobsBusy = errors.New("generation queue is full")

type generateInput struct {
	ExpectedScenarioRevision *int64 `json:"expected_scenario_revision,omitempty"`
	ExpectedParentScheduleID *int64 `json:"expected_parent_schedule_id,omitempty"`
	ScenarioID               int64  `json:"scenario_id,omitempty"`
	RequestedLayer           string `json:"layer,omitempty"`
	VUCVersionID             *int64 `json:"vuc_version_id,omitempty"`
	TimeMode                 string `json:"time_mode"`
	DurationSeconds          *int   `json:"duration_seconds"`
	Name                     string `json:"name"`
	BudgetSeconds            int    `json:"budget_seconds"`
	Seed                     uint64 `json:"seed"`
	WeightProfileID          *int64 `json:"weight_profile_id"`
	// Weights are raw per-run effective weights when no saved profile is referenced.
	Weights            map[string]float64 `json:"weights"`
	StopWhenZero       bool               `json:"stop_when_zero"`
	TotalBudgetSeconds int                `json:"total_budget_seconds"`
	// continuation fields are set internally or by /continue.
	ContinuationOf         string        `json:"continuation_of,omitempty"`
	ContinueFromScheduleID *int64        `json:"continue_from_schedule_id,omitempty"`
	Attempt                int           `json:"attempt,omitempty"`
	Resume                 *stageb.State `json:"-"`
	scenarioID             int64
	layer                  engine.StudyFormLayer
	parentScheduleID       int64
	vucVersionID           int64
	ownerID                int64
}

// Zero is reserved for jobs without a deadline in storage.
func generationBudget(v *validator, mode string, duration *int, legacy int) int {
	switch mode {
	case "":
		if duration != nil {
			v.addf("duration_seconds", "requires time_mode duration")
		}
		if legacy == 0 {
			return 30
		}
		v.between("budget_seconds", int64(legacy), 1, maxGenerationSeconds)
		return legacy
	case "duration":
		if duration == nil || legacy != 0 {
			v.addf("duration_seconds", "provide duration_seconds alone")
			return 0
		}
		v.between("duration_seconds", int64(*duration), 1, maxGenerationSeconds)
		return *duration
	case "until_stopped":
		if duration != nil || legacy != 0 {
			v.addf("time_mode", "until_stopped excludes duration_seconds and budget_seconds")
		}
	default:
		v.addf("time_mode", "expected duration or until_stopped")
	}
	return 0
}

func timeMode(seconds int) string {
	if seconds == 0 {
		return "until_stopped"
	}
	return "duration"
}

func (in *generateInput) validate() error {
	var v validator
	v.text("name", &in.Name, 0, 120)
	in.BudgetSeconds = generationBudget(&v, in.TimeMode, in.DurationSeconds, in.BudgetSeconds)
	if in.TimeMode == "until_stopped" {
		in.StopWhenZero = false
	}
	if in.WeightProfileID != nil && *in.WeightProfileID <= 0 {
		v.addf("weight_profile_id", "must be a positive id")
	}
	if err := validateWeights(in.Weights); err != nil {
		return err
	}
	if in.TotalBudgetSeconds < 0 {
		v.addf("total_budget_seconds", "must be >= 0")
	}
	if in.VUCVersionID != nil && (in.ScenarioID <= 0 || *in.VUCVersionID <= 0) {
		v.addf("vuc_version_id", "requires a positive scenario_id and version id")
	}
	if in.ScenarioID < 0 {
		v.addf("scenario_id", "must be positive when provided")
	}
	if in.RequestedLayer != "" && in.RequestedLayer != "full_time" && in.RequestedLayer != "full_time_part_time" && in.RequestedLayer != "all_forms" {
		v.addf("layer", "must be full_time, full_time_part_time, or all_forms")
	}
	if in.RequestedLayer != "" && in.ScenarioID == 0 {
		v.addf("layer", "requires scenario_id")
	}
	if in.ExpectedScenarioRevision != nil || in.ExpectedParentScheduleID != nil {
		if in.ScenarioID == 0 || !validRunPrecondition(in.ExpectedScenarioRevision, in.ExpectedParentScheduleID) {
			v.addf("expected_scenario_revision", "a scenario and both revision and parent preconditions are required")
		}
	}
	return v.err()
}

func (in *continueInput) validate() error {
	var v validator
	in.BudgetSeconds = generationBudget(&v, in.TimeMode, in.DurationSeconds, in.BudgetSeconds)
	if in.TimeMode == "until_stopped" {
		in.StopWhenZero = false
	}
	if err := validateWeights(in.Weights); err != nil {
		return err
	}
	if in.TotalBudgetSeconds < 0 {
		v.addf("total_budget_seconds", "must be >= 0")
	}
	if in.ExpectedScenarioRevision != nil || in.ExpectedParentScheduleID != nil {
		if !validRunPrecondition(in.ExpectedScenarioRevision, in.ExpectedParentScheduleID) {
			v.addf("expected_scenario_revision", "both revision and parent preconditions are required")
		}
	}
	return v.err()
}

func validRunPrecondition(revision, parent *int64) bool {
	return revision != nil && parent != nil && *revision >= 0 && *parent >= 0
}

// continueInput configures a continuation of one generation job; it reuses the soft-weight rules
// of generateInput without a persisted weight profile.
type continueInput struct {
	ExpectedScenarioRevision *int64             `json:"expected_scenario_revision,omitempty"`
	ExpectedParentScheduleID *int64             `json:"expected_parent_schedule_id,omitempty"`
	TimeMode                 string             `json:"time_mode"`
	DurationSeconds          *int               `json:"duration_seconds"`
	Name                     string             `json:"name"`
	BudgetSeconds            int                `json:"budget_seconds"`
	Seed                     uint64             `json:"seed"`
	Weights                  map[string]float64 `json:"weights"`
	StopWhenZero             bool               `json:"stop_when_zero"`
	TotalBudgetSeconds       int                `json:"total_budget_seconds"`
	Attempt                  int                `json:"attempt"`
	ownerID                  int64
}

// validateWeights checks the raw soft-criterion weights of a run.
func validateWeights(weights map[string]float64) error {
	var v validator
	for k, w := range weights {
		if _, ok := soft.ParseCriterion(k); !ok {
			v.addf("weights", "unknown criterion %q", k)
		}
		if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 {
			v.addf("weights", "criterion %q must be >= 0", k)
			continue
		}
		if k != "historical_preferences" && w != math.Trunc(w) {
			v.addf("weights", "criterion %q must be an integer", k)
		}
	}
	return v.err()
}

type generationJob struct {
	owner         pgx.Tx
	restore       *generation.SearchState
	mu            sync.RWMutex
	id            string
	name          string
	status        string
	budgetSeconds int
	seed          uint64
	progress      generation.Progress
	bestRevision  string
	result        *generation.Result
	err           string
	cancel        context.CancelFunc
	scheduleID    int64
	// WeightProfileID and WeightsSnapshot describe the effective weights for this job.
	weightProfileID        *int64
	weightsSnapshot        map[string]float64
	stageBState            *stageb.State
	continuationOf         string
	continueFromScheduleID *int64
	attempt                int
	totalBudgetSeconds     int
	stopWhenZero           bool
	scenarioID             int64
	layer                  engine.StudyFormLayer
	parentScheduleID       int64
	vucVersionID           int64
	createdAt              time.Time
	startedAt              *time.Time
	finishedAt             *time.Time
}

type jobView struct {
	ScenarioID             int64                      `json:"scenario_id,omitempty"`
	Layer                  engine.StudyFormLayer      `json:"layer,omitempty"`
	TimeMode               string                     `json:"time_mode"`
	DurationSeconds        int                        `json:"duration_seconds,omitempty"`
	ID                     string                     `json:"id"`
	Status                 string                     `json:"status"`
	Stage                  string                     `json:"stage"`
	Progress               int                        `json:"progress"`
	Lessons                int                        `json:"lessons"`
	Placed                 int                        `json:"placed"`
	HardViolations         int                        `json:"hard_violations"`
	SoftPenalty            float64                    `json:"soft_penalty"`
	Steps                  int64                      `json:"steps"`
	Elapsed                string                     `json:"elapsed"`
	BudgetSeconds          int                        `json:"budget_seconds"`
	BestRevision           string                     `json:"best_revision,omitempty"`
	Preview                *generation.Preview        `json:"preview,omitempty"`
	ScheduleID             int64                      `json:"schedule_id,omitempty"`
	Result                 *generation.Result         `json:"result,omitempty"`
	Error                  string                     `json:"error,omitempty"`
	WeightProfileID        *int64                     `json:"weight_profile_id,omitempty"`
	WeightsSnapshot        map[string]float64         `json:"weights_snapshot,omitempty"`
	Soft                   []generation.SoftCriterion `json:"soft,omitempty"`
	ContinuationOf         string                     `json:"continuation_of,omitempty"`
	ContinueFromScheduleID *int64                     `json:"continue_from_schedule_id,omitempty"`
	Attempt                int                        `json:"attempt,omitempty"`
	TotalBudgetSeconds     int                        `json:"total_budget_seconds,omitempty"`
	StopWhenZero           bool                       `json:"stop_when_zero,omitempty"`
}

type jobManager struct {
	mu      sync.RWMutex
	jobs    map[string]*generationJob
	workers chan struct{}
	service *generation.Service
	st      *store.Store
}

func newJobManager(st *store.Store) *jobManager {
	return &jobManager{
		jobs: make(map[string]*generationJob), workers: make(chan struct{}, generationSlots()),
		service: generation.New(st), st: st,
	}
}

func (m *jobManager) start(actor store.Actor, in generateInput) (jobView, error) {
	if actor.Type == db.ActorTypeAiAgent && (in.ScenarioID <= 0 ||
		!validRunPrecondition(in.ExpectedScenarioRevision, in.ExpectedParentScheduleID)) {
		return jobView{}, unprocessable("Агенту нужно указать свой сценарий, его ревизию и последнее сохранённое расписание.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.jobs) >= maxGenerationJobs {
		for id, existing := range m.jobs {
			existing.mu.RLock()
			terminal := existing.status == "completed" || existing.status == "failed" || existing.status == "cancelled"
			existing.mu.RUnlock()
			if terminal {
				delete(m.jobs, id)
				if len(m.jobs) < maxGenerationJobs {
					break
				}
			}
		}
		if len(m.jobs) >= maxGenerationJobs {
			return jobView{}, errJobsBusy
		}
	}
	var rawID [16]byte
	if _, err := rand.Read(rawID[:]); err != nil {
		return jobView{}, fmt.Errorf("create generation job id: %w", err)
	}
	id := hex.EncodeToString(rawID[:])
	attempt := in.Attempt
	if attempt <= 0 {
		attempt = 1
	}
	var scenarioOwner pgx.Tx
	if in.ScenarioID > 0 {
		if in.ownerID <= 0 {
			return jobView{}, errors.New("scenario generation requires an authenticated owner")
		}
		var currentLayer string
		var active *string
		var parent *int64
		var pinnedVUC *int64
		var stateRevision int64
		var scenarioVersion int64
		var activeVersion pgtype.Int8
		var parentVersion pgtype.Int8
		if err := m.st.Pool().QueryRow(context.Background(), `SELECT sc.dataset_version_id,ad.dataset_version_id,st.current_layer,st.active_job_id,st.parent_schedule_id,st.vuc_version_id,st.revision,ps.dataset_version_id
			FROM planning_layer_state st JOIN planning_scenarios sc ON sc.id=st.scenario_id JOIN active_dataset ad ON ad.singleton
			LEFT JOIN schedules ps ON ps.id=st.parent_schedule_id WHERE st.scenario_id=$1 AND sc.owner_id=$2`, in.ScenarioID, in.ownerID).Scan(&scenarioVersion, &activeVersion, &currentLayer, &active, &parent, &pinnedVUC, &stateRevision, &parentVersion); err != nil {
			return jobView{}, err
		}
		if !activeVersion.Valid || scenarioVersion != activeVersion.Int64 {
			return jobView{}, store.ErrDatasetChanged
		}
		if in.ExpectedScenarioRevision != nil {
			var actualParent int64
			if parent != nil {
				actualParent = *parent
			}
			if stateRevision != *in.ExpectedScenarioRevision || actualParent != *in.ExpectedParentScheduleID {
				return jobView{}, &apiError{http.StatusConflict, "run_state_changed", "Сценарий изменился. Получите текущие layer revision и parent schedule."}
			}
		}
		if parent != nil && (!parentVersion.Valid || parentVersion.Int64 != scenarioVersion || parentVersion.Int64 != activeVersion.Int64) {
			return jobView{}, store.ErrDatasetChanged
		}
		if currentLayer == "complete" || active != nil {
			return jobView{}, &apiError{http.StatusConflict, "run_state_changed", "Сценарий уже выполняется или все его слои завершены."}
		}
		in.layer = engine.StudyFormLayer(currentLayer)
		in.scenarioID = in.ScenarioID
		if in.RequestedLayer != "" && in.RequestedLayer != currentLayer {
			return jobView{}, &apiError{http.StatusConflict, "run_state_changed", "Запрошенный слой больше не текущий."}
		}
		if parent != nil {
			in.parentScheduleID = *parent
		}
		if in.VUCVersionID != nil {
			var valid bool
			if err := m.st.Pool().QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM planning_versions WHERE id=$1 AND scenario_id=$2 AND vuc_day IN ('MO','TH'))`, *in.VUCVersionID, in.ScenarioID).Scan(&valid); err != nil || !valid {
				return jobView{}, errors.New("VUC version does not belong to the scenario")
			}
			in.vucVersionID = *in.VUCVersionID
			pinnedVUC = in.VUCVersionID
		} else if pinnedVUC != nil {
			in.vucVersionID = *pinnedVUC
		}
		if in.layer == "full_time" && parent == nil {
			// The first layer branches from the scenario's root and has no schedule parent.
		}
		ownerTx, lockErr := m.ownSearch(context.Background(), id)
		if lockErr != nil || ownerTx == nil {
			if lockErr == nil {
				lockErr = errors.New("cannot claim scenario generation job")
			}
			return jobView{}, lockErr
		}
		scenarioOwner = ownerTx
		err := m.st.InTx(context.Background(), func(q *db.Queries, tx pgx.Tx) error {
			var lockedLayer string
			var lockedActive *string
			var lockedRevision, baseVersion int64
			if err := tx.QueryRow(context.Background(), `SELECT current_layer,active_job_id,revision,current_version_id FROM planning_layer_state WHERE scenario_id=$1 FOR UPDATE`, in.ScenarioID).Scan(&lockedLayer, &lockedActive, &lockedRevision, &baseVersion); err != nil {
				return err
			}
			if lockedLayer != currentLayer || lockedActive != nil || lockedRevision != stateRevision {
				return &apiError{http.StatusConflict, "run_state_changed", "Слой сценария изменился перед запуском."}
			}
			var hasDraft bool
			if err := tx.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM planning_drafts WHERE scenario_id=$1)`, in.ScenarioID).Scan(&hasDraft); err != nil {
				return err
			}
			if hasDraft {
				return errors.New("commit or reject the open draft before starting generation")
			}
			activeLocked, err := q.ShareActiveDataset(context.Background())
			if err != nil {
				return err
			}
			if !activeLocked.Valid || activeLocked.Int64 != scenarioVersion {
				return store.ErrDatasetChanged
			}
			if parent != nil {
				var version pgtype.Int8
				if err := tx.QueryRow(context.Background(), `SELECT dataset_version_id FROM schedules WHERE id=$1`, *parent).Scan(&version); err != nil {
					return err
				}
				if !version.Valid || version.Int64 != scenarioVersion {
					return store.ErrDatasetChanged
				}
			}
			if _, err := tx.Exec(context.Background(), `INSERT INTO schedule_jobs (id,name,status,budget_seconds,seed,scenario_id,layer,continuation_of,continue_from_schedule_id,attempt) VALUES ($1,$2,'queued',$3,$4,$5,$6,NULLIF($7::text,''),$8,$9)`, id, in.Name, in.BudgetSeconds, int64(in.Seed), in.ScenarioID, currentLayer, in.ContinuationOf, in.ContinueFromScheduleID, attempt); err != nil {
				return err
			}
			if err := store.RecordRunAccepted(context.Background(), tx, actor, id, in.ownerID, in.parentScheduleID, baseVersion); err != nil {
				return err
			}
			claimed, err := tx.Exec(context.Background(), `UPDATE planning_layer_state SET active_job_id=$2,vuc_version_id=COALESCE($3,vuc_version_id),updated_at=now() WHERE scenario_id=$1 AND active_job_id IS NULL AND current_layer=$4 AND parent_schedule_id IS NOT DISTINCT FROM $5 AND revision=$6`, in.ScenarioID, id, pinnedVUC, currentLayer, parent, stateRevision)
			if err != nil {
				return err
			}
			if claimed.RowsAffected() != 1 {
				return &apiError{http.StatusConflict, "run_state_changed", "Слой или сохранённый результат сменился перед запуском."}
			}
			return nil
		})
		if err != nil {
			_ = scenarioOwner.Rollback(context.Background())
			return jobView{}, err
		}
	} else {
		err := m.st.InTx(context.Background(), func(_ *db.Queries, tx pgx.Tx) error {
			if _, err := tx.Exec(context.Background(), `INSERT INTO schedule_jobs (id,name,status,budget_seconds,seed,continuation_of,continue_from_schedule_id,attempt) VALUES ($1,$2,'queued',$3,$4,NULLIF($5::text,''),$6,$7)`, id, in.Name, in.BudgetSeconds, int64(in.Seed), in.ContinuationOf, in.ContinueFromScheduleID, attempt); err != nil {
				return err
			}
			var parentID int64
			if in.ContinueFromScheduleID != nil {
				parentID = *in.ContinueFromScheduleID
			}
			return store.RecordRunAccepted(context.Background(), tx, actor, id, in.ownerID, parentID, 0)
		})
		if err != nil {
			return jobView{}, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &generationJob{
		id: id, name: in.Name, status: "queued", budgetSeconds: in.BudgetSeconds, cancel: cancel,
		weightProfileID: in.WeightProfileID, seed: in.Seed, continuationOf: in.ContinuationOf,
		attempt: in.Attempt, totalBudgetSeconds: in.TotalBudgetSeconds, stopWhenZero: in.StopWhenZero,
		continueFromScheduleID: in.ContinueFromScheduleID, createdAt: time.Now(), stageBState: in.Resume,
		scenarioID: in.scenarioID, layer: in.layer, parentScheduleID: in.parentScheduleID,
		vucVersionID: in.vucVersionID,
		owner:        scenarioOwner,
	}
	job.attempt = attempt
	if in.Weights != nil {
		job.weightsSnapshot = normalizeWeightSnapshot(in.Weights)
	}
	m.jobs[id] = job
	m.persistJob(ctx, job)
	go m.run(ctx, actor, in, job)
	return viewJob(job), nil
}

func (m *jobManager) run(ctx context.Context, actor store.Actor, in generateInput, job *generationJob) {
	defer job.cancel()
	defer func() {
		job.mu.RLock()
		terminalWithoutSchedule := (job.status == "failed" || job.status == "cancelled") && job.scheduleID == 0
		job.mu.RUnlock()
		if terminalWithoutSchedule && job.scenarioID > 0 {
			_, _ = m.st.Pool().Exec(context.Background(), `UPDATE planning_layer_state SET active_job_id=NULL,updated_at=now() WHERE scenario_id=$1 AND active_job_id=$2`, job.scenarioID, job.id)
		}
	}()
	stopMonitor := m.watchCancellation(ctx, job.id, job.cancel)
	defer stopMonitor()
	defer func() {
		if job.owner != nil {
			_ = job.owner.Rollback(context.Background())
		}
	}()
	// A recovered job already has a best result. Even an immediate stop must
	// hydrate it and save it; only fresh queued jobs can be discarded.
	queueCtx := ctx
	if job.restore != nil {
		queueCtx = context.WithoutCancel(ctx)
	}
	select {
	case m.workers <- struct{}{}:
		defer func() { <-m.workers }()
	case <-queueCtx.Done():
		job.mu.Lock()
		job.status = "cancelled"
		now := time.Now()
		job.finishedAt = &now
		m.persistJob(context.WithoutCancel(ctx), job)
		job.mu.Unlock()
		return
	}

	if queueCtx.Err() != nil {
		job.mu.Lock()
		job.status = "cancelled"
		now := time.Now()
		job.finishedAt = &now
		m.persistJob(context.WithoutCancel(ctx), job)
		job.mu.Unlock()
		return
	}

	if job.owner == nil {
		claimCtx, stopClaim := context.WithTimeout(ctx, 5*time.Second)
		owner, err := m.ownSearch(claimCtx, job.id)
		stopClaim()
		if err != nil || owner == nil {
			job.mu.Lock()
			job.status = "failed"
			job.err = "could not acquire generation ownership"
			if ctx.Err() != nil {
				job.status = "cancelled"
				job.err = ""
			}
			finished := time.Now()
			job.finishedAt = &finished
			if err != nil {
				m.persistJob(context.WithoutCancel(ctx), job)
			}
			job.mu.Unlock()
			return
		}
		job.owner = owner
	}
	job.mu.Lock()
	job.status = "running"
	now := time.Now()
	if job.restore != nil {
		now = now.Add(-job.restore.Elapsed)
	}
	job.startedAt = &now
	if _, err := m.st.Pool().Exec(context.WithoutCancel(ctx), `UPDATE schedule_run_initial SET first_started_at=COALESCE(first_started_at,clock_timestamp()) WHERE job_id=$1`, job.id); err != nil {
		job.status = "failed"
		job.err = "cannot record generation start"
		finished := time.Now()
		job.finishedAt = &finished
		m.persistJob(context.WithoutCancel(ctx), job)
		job.mu.Unlock()
		return
	}
	m.persistJob(context.WithoutCancel(ctx), job)
	job.mu.Unlock()
	result, err := m.service.Generate(ctx, actor, generation.Options{
		JobID: job.id, Restore: job.restore, UntilStopped: in.TimeMode == "until_stopped", Name: in.Name, Budget: time.Duration(in.BudgetSeconds) * time.Second, Seed: in.Seed,
		Layer: job.layer, ScenarioID: job.scenarioID, VUCVersionID: job.vucVersionID, ParentScheduleID: job.parentScheduleID,
		WeightProfileID: in.WeightProfileID,
		Weights:         weightsFromSnapshot(job.weightsSnapshot),
		Resume:          in.Resume, StopWhenZero: in.StopWhenZero,
		OnInitialInputs: func(weights map[string]float64, profileID *int64) {
			job.mu.Lock()
			job.weightsSnapshot, job.weightProfileID = weights, profileID
			m.persistJob(context.WithoutCancel(ctx), job)
			job.mu.Unlock()
		},
	}, func(p generation.Progress) {
		job.mu.Lock()
		if p.Preview != job.progress.Preview {
			job.bestRevision = previewRevision(p.Preview)
		}
		job.progress = p
		if p.Stage != "completed" {
			m.persistJob(context.WithoutCancel(ctx), job)
		}
		job.mu.Unlock()
	})
	job.mu.Lock()
	defer func() {
		now := time.Now()
		job.finishedAt = &now
		m.persistJob(context.WithoutCancel(ctx), job)
		job.mu.Unlock()
	}()
	switch {
	case errors.Is(err, context.Canceled):
		job.status = "cancelled"
	case err != nil:
		job.status = "failed"
		job.err = err.Error()
	case result.Cancelled || ctx.Err() != nil:
		result.Cancelled = true
		job.status = "cancelled"
		job.scheduleID = result.ScheduleID
		job.result = &result
		job.weightsSnapshot = result.WeightsSnapshot
		job.weightProfileID = result.WeightProfileID
		job.stageBState = result.StageBState
	case result.ScheduleID > 0:
		job.status = "completed"
		job.result = &result
		job.weightsSnapshot = result.WeightsSnapshot
		job.weightProfileID = result.WeightProfileID
		job.stageBState = result.StageBState
		job.scheduleID = result.ScheduleID
	default:
		job.status = "failed"
		job.err = "generation finished without a saved schedule"
	}
}

func (m *jobManager) persistJob(ctx context.Context, job *generationJob) {
	if m == nil || m.st == nil || m.st.Queries == nil || job == nil {
		return
	}
	status := job.status
	if status == "" {
		status = "queued"
	}
	var scheduleID pgtype.Int8
	if job.scheduleID > 0 {
		scheduleID = pgtype.Int8{Int64: job.scheduleID, Valid: true}
	}
	var profileID pgtype.Int8
	if job.weightProfileID != nil && *job.weightProfileID > 0 {
		profileID = pgtype.Int8{Int64: *job.weightProfileID, Valid: true}
	}
	var continueFromSchedule pgtype.Int8
	if job.continueFromScheduleID != nil {
		continueFromSchedule = pgtype.Int8{Int64: *job.continueFromScheduleID, Valid: true}
	}
	var continuationOf pgtype.Text
	if job.continuationOf != "" {
		continuationOf = pgtype.Text{String: job.continuationOf, Valid: true}
	}
	var errText pgtype.Text
	if job.err != "" {
		errText = pgtype.Text{String: job.err, Valid: true}
	}
	weights, _ := json.Marshal(job.weightsSnapshot)
	var preview []byte
	if job.progress.Preview != nil {
		preview, _ = json.Marshal(job.progress.Preview)
	}
	var result []byte
	if job.result != nil {
		result, _ = json.Marshal(job.result)
	}
	var stageBState []byte
	if job.stageBState != nil {
		stageBState, _ = json.Marshal(job.stageBState)
	}
	createdAt := job.createdAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	attempt := job.attempt
	if attempt <= 0 {
		attempt = 1
	}
	var startedAt, finishedAt pgtype.Timestamptz
	if job.startedAt != nil {
		startedAt = pgtype.Timestamptz{Time: *job.startedAt, Valid: true}
	}
	if job.finishedAt != nil {
		finishedAt = pgtype.Timestamptz{Time: *job.finishedAt, Valid: true}
	}
	var totalBudget pgtype.Int4
	if job.totalBudgetSeconds > 0 {
		totalBudget = pgtype.Int4{Int32: int32(job.totalBudgetSeconds), Valid: true}
	}
	_, _ = m.st.UpsertScheduleJob(ctx, db.UpsertScheduleJobParams{
		ID: job.id, Name: job.name, Status: status, Stage: job.progress.Stage,
		Progress: int32(job.progress.Percent), Lessons: int32(job.progress.Lessons), Placed: int32(job.progress.Placed),
		HardViolations: int32(job.progress.HardViolations), SoftPenalty: job.progress.SoftPenalty,
		Steps: job.progress.Steps, Elapsed: job.progress.Elapsed, BudgetSeconds: int32(job.budgetSeconds),
		Seed: int64(job.seed), Error: errText, ScheduleID: scheduleID, WeightProfileID: profileID,
		WeightsSnapshot: weights, Preview: preview, Result: result, ContinuationOf: continuationOf,
		ContinueFromScheduleID: continueFromSchedule, Attempt: int32(attempt), TotalBudgetSeconds: totalBudget,
		StopWhenZero: job.stopWhenZero, StagebState: stageBState, CheckpointAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		Column27: createdAt, StartedAt: startedAt, FinishedAt: finishedAt,
		ScenarioID: pgtype.Int8{Int64: job.scenarioID, Valid: job.scenarioID != 0}, Layer: pgtype.Text{String: string(job.layer), Valid: job.layer != ""},
	})
}

func weightsFromSnapshot(m map[string]float64) *soft.Weights {
	if m == nil {
		return nil
	}
	w := soft.DefaultWeights()
	for k, v := range m {
		if c, ok := soft.ParseCriterion(k); ok {
			w[c] = v
		}
	}
	return &w
}

func normalizeWeightSnapshot(m map[string]float64) map[string]float64 {
	w := soft.DefaultWeights()
	for k, v := range m {
		if c, ok := soft.ParseCriterion(k); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && (c == soft.HistoricalPreferences || v == math.Trunc(v)) {
			w[c] = v
		}
	}
	out := make(map[string]float64, soft.NumCriteria)
	for c := soft.Criterion(0); c < soft.NumCriteria; c++ {
		out[c.Key()] = w[c]
	}
	return out
}

func jobFromDBRow(row db.ScheduleJob) *generationJob {
	j := &generationJob{
		id: row.ID, name: row.Name, status: row.Status, budgetSeconds: int(row.BudgetSeconds), seed: uint64(row.Seed),
		progress: generation.Progress{Stage: row.Stage, Percent: int(row.Progress), Lessons: int(row.Lessons),
			Placed: int(row.Placed), HardViolations: int(row.HardViolations), SoftPenalty: row.SoftPenalty,
			Steps: row.Steps, Elapsed: row.Elapsed},
		err:                    textFromPgtype(row.Error),
		scheduleID:             pInt8(row.ScheduleID),
		continuationOf:         textFromPgtype(row.ContinuationOf),
		continueFromScheduleID: int64Ptr(row.ContinueFromScheduleID),
		weightProfileID:        int64Ptr(row.WeightProfileID),
		weightsSnapshot:        mapFromJSON(row.WeightsSnapshot),
		attempt:                int(row.Attempt), totalBudgetSeconds: pInt4ToInt(row.TotalBudgetSeconds),
		stopWhenZero: row.StopWhenZero,
		scenarioID:   pInt8(row.ScenarioID), layer: engine.StudyFormLayer(textFromPgtype(row.Layer)),
		createdAt: timestamptzToTime(row.CreatedAt), startedAt: timestamptzToTimePtr(row.StartedAt),
		finishedAt: timestamptzToTimePtr(row.FinishedAt),
	}
	if len(row.StagebState) > 0 {
		var st stageb.State
		if err := json.Unmarshal(row.StagebState, &st); err == nil {
			j.stageBState = &st
		}
	}
	if len(row.Preview) > 0 {
		var pv *generation.Preview
		if err := json.Unmarshal(row.Preview, &pv); err == nil {
			j.progress.Preview = pv
			j.bestRevision = previewRevision(pv)
		}
	}
	if len(row.Result) > 0 {
		var res *generation.Result
		if err := json.Unmarshal(row.Result, &res); err == nil {
			j.result = res
		}
	}
	return j
}

func textFromPgtype(t pgtype.Text) string {
	if !t.Valid {
		return ""
	}
	return t.String
}

func pInt8(v pgtype.Int8) int64 {
	if !v.Valid {
		return 0
	}
	return v.Int64
}

func pInt4ToInt(v pgtype.Int4) int {
	if !v.Valid {
		return 0
	}
	return int(v.Int32)
}

func timestamptzToTime(t pgtype.Timestamptz) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time
}

func timestamptzToTimePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	tt := t.Time
	return &tt
}

func mapFromJSON(b []byte) map[string]float64 {
	out := map[string]float64{}
	if len(b) == 0 {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func scheduleJobFromDB(row db.ScheduleJob) jobView {
	var weights map[string]float64
	if len(row.WeightsSnapshot) > 0 {
		_ = json.Unmarshal(row.WeightsSnapshot, &weights)
	}
	var preview *generation.Preview
	if len(row.Preview) > 0 {
		_ = json.Unmarshal(row.Preview, &preview)
	}
	var result *generation.Result
	if len(row.Result) > 0 {
		_ = json.Unmarshal(row.Result, &result)
	}
	v := jobView{
		ScenarioID: pInt8(row.ScenarioID), Layer: engine.StudyFormLayer(textFromPgtype(row.Layer)),
		TimeMode: timeMode(int(row.BudgetSeconds)), DurationSeconds: int(row.BudgetSeconds), ID: row.ID, Status: row.Status, Stage: row.Stage, Progress: int(row.Progress),
		Lessons: int(row.Lessons), Placed: int(row.Placed), HardViolations: int(row.HardViolations),
		SoftPenalty: row.SoftPenalty, Steps: row.Steps, Elapsed: row.Elapsed, BudgetSeconds: int(row.BudgetSeconds),
		Preview: preview, BestRevision: previewRevision(preview), Result: result, WeightProfileID: int64Ptr(row.WeightProfileID),
		WeightsSnapshot: weights,
	}
	if row.ScheduleID.Valid {
		v.ScheduleID = row.ScheduleID.Int64
	}
	if result != nil {
		v.Soft = result.Soft
	}
	if row.ContinuationOf.Valid {
		v.ContinuationOf = row.ContinuationOf.String
	}
	if row.ContinueFromScheduleID.Valid {
		v.ContinueFromScheduleID = int64Ptr(row.ContinueFromScheduleID)
	}
	v.Attempt = int(row.Attempt)
	if row.TotalBudgetSeconds.Valid {
		v.TotalBudgetSeconds = int(row.TotalBudgetSeconds.Int32)
	}
	v.StopWhenZero = row.StopWhenZero
	if row.Error.Valid {
		v.Error = row.Error.String
	}
	return v
}

func int64Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Int64
	return &x
}

func (m *jobManager) get(id string) (jobView, bool) {
	m.mu.RLock()
	job, ok := m.jobs[id]
	m.mu.RUnlock()
	if !ok {
		return jobView{}, false
	}
	return viewJob(job), true
}

func (m *jobManager) stop(id string) bool {
	m.mu.RLock()
	job, ok := m.jobs[id]
	m.mu.RUnlock()
	if !ok {
		return false
	}
	job.mu.RLock()
	cancel := job.cancel
	job.mu.RUnlock()
	cancel()
	return true
}

// requestStop persists cancellation so a worker in another API process sees it.
func (m *jobManager) requestStop(ctx context.Context, id string, actors ...store.Actor) (bool, error) {
	var accepted bool
	var actor store.Actor
	if len(actors) > 0 {
		actor = actors[0]
	}
	err := m.st.InTx(ctx, func(q *db.Queries, tx pgx.Tx) error {
		var scenarioID *int64
		err := tx.QueryRow(ctx, `UPDATE schedule_jobs SET cancel_requested=true,updated_at=now()
			WHERE id=$1 AND status IN ('queued','running') AND NOT cancel_requested RETURNING scenario_id`, id).Scan(&scenarioID)
		if !errors.Is(err, pgx.ErrNoRows) {
			if err != nil {
				return err
			}
			accepted = true
			event := store.RunEvent{Kind: "stopped", JobID: id}
			if scenarioID != nil {
				event.ScenarioID = *scenarioID
			}
			return store.AppendRunEvent(ctx, tx, actor, event)
		}
		row, err := q.GetScheduleJob(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		accepted = row.CancelRequested || row.Status == "completed" || row.Status == "cancelled" || row.Status == "failed"
		return nil
	})
	if err == nil && accepted {
		m.stop(id)
	}
	return accepted, err
}

func (m *jobManager) watchCancellation(ctx context.Context, id string, cancel context.CancelFunc) func() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				var requested bool
				if err := m.st.Pool().QueryRow(ctx, `SELECT cancel_requested FROM schedule_jobs WHERE id=$1`, id).Scan(&requested); err == nil && requested {
					cancel()
					return
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (m *jobManager) getJob(id string) (*generationJob, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[id]
	return job, ok
}

// sourceJob resolves a job from the in-memory queue or from the persisted schedule_jobs history.
func (m *jobManager) sourceJob(ctx context.Context, id string) (*generationJob, error) {
	if job, ok := m.getJob(id); ok {
		return job, nil
	}
	row, err := m.st.GetScheduleJob(ctx, id)
	if err != nil {
		return nil, orNotFound(err, "schedule job")
	}
	return jobFromDBRow(row), nil
}

// continueJob starts a new generation job that resumes the stage B checkpoint of the source job.
func (m *jobManager) continueJob(ctx context.Context, actor store.Actor, id string, in continueInput) (jobView, error) {
	src, err := m.sourceJob(ctx, id)
	if err != nil {
		return jobView{}, err
	}
	if src == nil {
		return jobView{}, notFound("schedule job")
	}
	src.mu.RLock()
	weights := weightsFromSnapshot(src.weightsSnapshot)
	if in.Weights != nil {
		weights = weightsFromSnapshot(in.Weights)
	}
	var weightsMap map[string]float64
	if weights != nil {
		weightsMap = weightsSnapshot(*weights)
	}
	next := generateInput{
		ExpectedScenarioRevision: in.ExpectedScenarioRevision, ExpectedParentScheduleID: in.ExpectedParentScheduleID,
		TimeMode: in.TimeMode, DurationSeconds: in.DurationSeconds, Name: src.name, ownerID: in.ownerID,
		ScenarioID: src.scenarioID, RequestedLayer: string(src.layer),
		BudgetSeconds:          in.BudgetSeconds,
		Seed:                   src.seed,
		Weights:                weightsMap,
		WeightProfileID:        src.weightProfileID,
		StopWhenZero:           in.StopWhenZero,
		TotalBudgetSeconds:     in.TotalBudgetSeconds,
		Resume:                 src.stageBState,
		ContinuationOf:         src.id,
		ContinueFromScheduleID: src.continueFromScheduleID,
		Attempt:                src.attempt + 1,
	}
	if src.scheduleID > 0 {
		scheduleID := src.scheduleID
		next.ContinueFromScheduleID = &scheduleID
	}
	src.mu.RUnlock()
	if actor.Type == db.ActorTypeAiAgent && (next.ContinueFromScheduleID == nil || in.ExpectedParentScheduleID == nil ||
		*next.ContinueFromScheduleID != *in.ExpectedParentScheduleID) {
		return jobView{}, &apiError{http.StatusConflict, "run_state_changed", "Продолжить можно только попытку, чей сохранённый результат остаётся текущим."}
	}
	if id := next.ContinueFromScheduleID; id != nil {
		row, err := m.st.GetSchedule(ctx, *id)
		if err != nil {
			return jobView{}, orNotFound(err, "schedule")
		}
		if row.Archived {
			return jobView{}, &apiError{http.StatusConflict, "schedule_archived", "Нельзя продолжить расчёт с другим набором данных."}
		}
	}
	job, err := m.start(actor, next)
	if err != nil {
		return jobView{}, err
	}
	return job, nil
}

func (m *jobManager) hasWeightProfileInUse(id int64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, job := range m.jobs {
		job.mu.RLock()
		inUse := job.weightProfileID != nil && *job.weightProfileID == id
		job.mu.RUnlock()
		if inUse {
			return true
		}
	}
	return false
}

func (m *jobManager) hasActive() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, job := range m.jobs {
		job.mu.RLock()
		active := job.status == "queued" || job.status == "running"
		job.mu.RUnlock()
		if active {
			return true
		}
	}
	return false
}

// jobResultSoft lists the soft criteria of the best result, if there is one.
func (j *generationJob) jobResultSoft() []generation.SoftCriterion {
	if j.result == nil {
		return nil
	}
	return j.result.Soft
}

func viewJob(job *generationJob) jobView {
	job.mu.RLock()
	defer job.mu.RUnlock()
	v := jobView{
		ScenarioID: job.scenarioID, Layer: job.layer,
		TimeMode: timeMode(job.budgetSeconds), DurationSeconds: job.budgetSeconds, ID: job.id, Status: job.status, Stage: job.progress.Stage, Progress: job.progress.Percent,
		Lessons: job.progress.Lessons, Placed: job.progress.Placed,
		HardViolations: job.progress.HardViolations, SoftPenalty: job.progress.SoftPenalty,
		Steps: job.progress.Steps, Elapsed: job.progress.Elapsed, BudgetSeconds: job.budgetSeconds,
		Preview: job.progress.Preview, BestRevision: job.bestRevision, Error: job.err,
		WeightProfileID: job.weightProfileID, WeightsSnapshot: job.weightsSnapshot,
		Soft:                   job.jobResultSoft(),
		ContinuationOf:         job.continuationOf,
		ContinueFromScheduleID: job.continueFromScheduleID,
		Attempt:                job.attempt,
		TotalBudgetSeconds:     job.totalBudgetSeconds,
		StopWhenZero:           job.stopWhenZero,
	}
	if job.status == "running" && job.startedAt != nil {
		v.Elapsed = time.Since(*job.startedAt).Round(time.Millisecond).String()
	}
	if job.result != nil {
		result := *job.result
		result.Violations = slices.Clone(job.result.Violations)
		v.Result = &result
		v.ScheduleID = result.ScheduleID
	}
	return v
}

func (s *server) registerGeneration() {
	s.jobs = newJobManager(s.store)
	if s.store != nil && s.store.Pool() != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.jobs.recoverSearches(ctx); err != nil {
			s.logger.Error("failed to restore generation jobs", "error", err)
		}
	}
	admin := func(pattern string, h http.HandlerFunc) {
		s.handle(pattern, auth.Require(auth.RoleAdmin)(s.withStore(h)))
	}
	admin("POST /api/schedule-jobs", s.postScheduleJob)
	admin("GET /api/schedule-jobs", s.listScheduleJobs)
	admin("GET /api/schedule-jobs/{id}", s.getScheduleJob)
	admin("POST /api/schedule-jobs/{id}/previews", s.pinScheduleJobPreview)
	admin("GET /api/schedule-jobs/{id}/previews/{revision}", s.readPinnedScheduleJobPreview)
	admin("POST /api/schedule-jobs/{id}/stop", s.stopScheduleJob)
	admin("POST /api/schedule-jobs/{id}/continue", s.continueScheduleJob)
	admin("GET /api/schedules", s.listSchedules)
	admin("GET /api/schedules/{id}", s.getSchedule)
	admin("POST /api/schedules/{id}/move", s.postScheduleMove)
	admin("GET /api/schedules/{id}/draft", s.getScheduleDraft)
	admin("POST /api/schedules/{id}/draft/evaluate", s.evaluateScheduleDraft)
	admin("POST /api/schedules/{id}/draft/move", s.postScheduleDraftMove)
	admin("POST /api/schedules/{id}/draft/undo", s.postScheduleDraftUndo)
	admin("POST /api/schedules/{id}/draft/redo", s.postScheduleDraftRedo)
	admin("POST /api/schedules/{id}/draft/reject", s.postScheduleDraftReject)
	admin("POST /api/schedules/{id}/draft/commit", s.postScheduleDraftCommit)
}

func (s *server) postScheduleJob(w http.ResponseWriter, r *http.Request) {
	var in generateInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := in.validate(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	principal, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	in.ownerID = principal.UserID
	job, err := s.jobs.start(principal.Actor(), in)
	if err != nil {
		if errors.Is(err, errJobsBusy) {
			w.Header().Set("Retry-After", "5")
			httpx.WriteError(w, http.StatusTooManyRequests, "jobs_busy", "the generation queue is full, retry shortly")
			return
		}
		if errors.Is(err, store.ErrDatasetChanged) {
			httpx.WriteError(w, http.StatusConflict, "dataset_changed", "scenario or parent schedule references a different dataset version")
			return
		}
		var domain *apiError
		if errors.As(err, &domain) {
			s.writeError(w, err, opWrite)
			return
		}
		s.logger.Error("cannot create generation job", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "cannot create generation job")
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, job)
}

func (s *server) getScheduleJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validJobID(id) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "job id must be a 32-character hexadecimal id")
		return
	}
	if err := s.requireVisibleScheduleJob(r, id); err != nil {
		s.writeError(w, err, opRead)
		return
	}
	job, ok := s.jobs.get(id)
	if !ok {
		row, err := s.store.GetScheduleJob(r.Context(), id)
		if err != nil {
			s.writeError(w, orNotFound(err, "schedule job"), opRead)
			return
		}
		job = scheduleJobFromDB(row)
	}
	httpx.WriteJSON(w, http.StatusOK, job)
}

func (s *server) listScheduleJobs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		rows, err := q.ListScheduleJobs(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		out := make([]jobView, 0, len(rows))
		for i := range rows {
			out = append(out, scheduleJobFromDB(rows[i]))
		}
		return out, nil
	})
}

func (s *server) continueScheduleJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validJobID(id) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "job id must be a 32-character hexadecimal id")
		return
	}
	if err := s.requireVisibleScheduleJob(r, id); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in continueInput
	if !s.decode(w, r, &in) {
		return
	}
	principal, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	in.ownerID = principal.UserID
	job, err := s.jobs.continueJob(r.Context(), principal.Actor(), id, in)
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, job)
}

func (s *server) stopScheduleJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validJobID(id) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "job id must be a 32-character hexadecimal id")
		return
	}
	if err := s.requireVisibleScheduleJob(r, id); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	principal, _ := auth.FromContext(r.Context())
	stopped, err := s.jobs.requestStop(r.Context(), id, principal.Actor())
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	if !stopped {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "schedule job not found")
		return
	}
	row, err := s.store.GetScheduleJob(r.Context(), id)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, scheduleJobFromDB(row))
}

// Scenario-bound jobs follow the same owner boundary as scenario history and
// pinned previews. Old jobs without a scenario remain shared between admins.
func (s *server) requireVisibleScheduleJob(r *http.Request, id string) error {
	p, _ := auth.FromContext(r.Context())
	var present bool
	err := s.store.Pool().QueryRow(r.Context(), `SELECT EXISTS (
		SELECT 1 FROM schedule_jobs j
		WHERE j.id=$1 AND (j.scenario_id IS NULL OR EXISTS (
			SELECT 1 FROM planning_scenarios sc WHERE sc.id=j.scenario_id AND sc.owner_id=$2
		))
	)`, id, p.UserID).Scan(&present)
	if err != nil {
		return err
	}
	if !present {
		return notFound("schedule job")
	}
	return nil
}

func validJobID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
