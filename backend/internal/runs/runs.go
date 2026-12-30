// Package runs projects durable scheduling-domain data into the run journal.
// Its callers must authenticate and authorize access to the scheduling domain.
package runs

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/jackc/pgx/v5"
)

// Actor identifies a human, agent, or system participant in the run journal.
type Actor struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
}

// DatasetSummary contains available input counts; a nil field represents an unknown count, not zero.
type DatasetSummary struct {
	Groups          *int `json:"groups,omitempty"`
	Teachers        *int `json:"teachers,omitempty"`
	Rooms           *int `json:"rooms,omitempty"`
	CurriculumItems *int `json:"curriculum_items,omitempty"`
	Lessons         *int `json:"lessons,omitempty"`
}

// Dataset identifies the dataset version used by a run and any available descriptive metadata.
type Dataset struct {
	ID             int64           `json:"id"`
	AcademicPeriod string          `json:"academic_period,omitempty"`
	Name           string          `json:"name,omitempty"`
	Summary        *DatasetSummary `json:"summary,omitempty"`
}

// Outcome summarizes placement completeness and constraint violations for a run's result.
type Outcome struct {
	Lessons        int     `json:"lessons"`
	Placed         int     `json:"placed"`
	HardViolations int     `json:"hard_violations"`
	SoftPenalty    float64 `json:"soft_penalty"`
	Ready          *bool   `json:"ready,omitempty"`
}

// Run is a journal view of one generation attempt, its inputs, lifecycle, and result.
type Run struct {
	ID                string             `json:"id"`
	Name              string             `json:"name"`
	Status            string             `json:"status"`
	Layer             string             `json:"layer,omitempty"`
	ScenarioID        int64              `json:"scenario_id,omitempty"`
	ScenarioName      string             `json:"scenario_name,omitempty"`
	Owner             *Actor             `json:"owner,omitempty"`
	Initiator         *Actor             `json:"initiator,omitempty"`
	Stopper           *Actor             `json:"stopper,omitempty"`
	Dataset           *Dataset           `json:"dataset,omitempty"`
	EffectiveWeights  map[string]float64 `json:"effective_weights,omitempty"`
	WeightProfileID   *int64             `json:"weight_profile_id,omitempty"`
	WeightProfileName string             `json:"weight_profile_name,omitempty"`
	Seed              *uint64            `json:"seed,omitempty"`
	SeedExact         string             `json:"seed_exact"`
	ContinuationOf    string             `json:"continuation_of,omitempty"`
	Attempt           int                `json:"attempt,omitempty"`
	TimeMode          string             `json:"time_mode"`
	DurationSeconds   int                `json:"duration_seconds,omitempty"`
	CreatedAt         time.Time          `json:"created_at"`
	StartedAt         *time.Time         `json:"started_at,omitempty"`
	FinishedAt        *time.Time         `json:"finished_at,omitempty"`
	ScheduleID        int64              `json:"schedule_id,omitempty"`
	ParentScheduleID  int64              `json:"parent_schedule_id,omitempty"`
	ResultVersionID   int64              `json:"result_version_id,omitempty"`
	ApprovalState     string             `json:"approval_state"`
	CanManage         bool               `json:"can_manage"`
	Outcome           *Outcome           `json:"outcome,omitempty"`
}

// Event records a timestamped change associated with a run or its scenario.
type Event struct {
	ID               string          `json:"id"`
	Kind             string          `json:"kind"`
	At               time.Time       `json:"at"`
	Actor            *Actor          `json:"actor,omitempty"`
	ScenarioID       int64           `json:"scenario_id,omitempty"`
	JobID            string          `json:"job_id,omitempty"`
	BeforeScheduleID int64           `json:"before_schedule_id,omitempty"`
	AfterScheduleID  int64           `json:"after_schedule_id,omitempty"`
	BeforeVersionID  int64           `json:"before_version_id,omitempty"`
	AfterVersionID   int64           `json:"after_version_id,omitempty"`
	DraftRevision    int64           `json:"draft_revision,omitempty"`
	Details          json.RawMessage `json:"details,omitempty"`
}

// Filter narrows the run list by scenario and selects a page before an optional run ID.
type Filter struct {
	ScenarioID int64
	Before     string
	Limit      int
}

// Page contains one page of runs and the cursor for the next page, if any.
type Page struct {
	Runs       []Run  `json:"runs"`
	NextBefore string `json:"next_before,omitempty"`
}

// RunDetail pairs a run with a page of its events and a cursor for older events.
type RunDetail struct {
	Run              Run     `json:"run"`
	Events           []Event `json:"events"`
	EventsTruncated  bool    `json:"events_truncated,omitempty"`
	NextEventsBefore string  `json:"next_events_before,omitempty"`
}

// ErrCursor means a pagination cursor does not identify a record in the selected scope.
var ErrCursor = errors.New("unknown run pagination cursor")

const runProjection = `
SELECT jsonb_strip_nulls(jsonb_build_object(
	'id',j.id,'name',j.name,'status',j.status,'layer',j.layer,'scenario_id',j.scenario_id,
	'scenario_name',scenario.name,
	'owner',CASE WHEN own.id IS NOT NULL THEN jsonb_build_object(
		'type',CASE WHEN own.role='ai_agent' THEN 'agent' ELSE 'human' END,
		'id',own.id::text,'display_name',COALESCE(NULLIF(own.display_name,''),own.login)) END,
	'initiator',CASE WHEN initial.initiator_id IS NOT NULL THEN jsonb_build_object(
		'type',CASE initial.initiator_type WHEN 'ai_agent' THEN 'agent' WHEN 'solver' THEN 'system' ELSE 'human' END,
		'id',initial.initiator_id,'display_name',initial.initiator_display_name) END,
	'stopper',CASE WHEN stop.actor_id IS NOT NULL THEN jsonb_build_object(
		'type',CASE stop.actor_type WHEN 'ai_agent' THEN 'agent' WHEN 'solver' THEN 'system' ELSE 'human' END,
		'id',stop.actor_id,'display_name',stop.actor_display_name) END,
	'dataset',CASE WHEN version.id IS NOT NULL THEN jsonb_build_object(
		'id',version.id,'academic_period',period.label,'name',portable.payload->>'name',
		'summary',CASE WHEN snap.snapshot IS NOT NULL THEN jsonb_build_object(
			'groups',CASE WHEN jsonb_typeof(snap.snapshot#>'{Input,Groups}')='array' THEN jsonb_array_length(snap.snapshot#>'{Input,Groups}') END,
			'teachers',CASE WHEN jsonb_typeof(snap.snapshot#>'{Input,Teachers}')='array' THEN jsonb_array_length(snap.snapshot#>'{Input,Teachers}') END,
			'rooms',CASE WHEN jsonb_typeof(snap.snapshot#>'{Input,Rooms}')='array' THEN jsonb_array_length(snap.snapshot#>'{Input,Rooms}') END,
			'lessons',CASE WHEN jsonb_typeof(snap.snapshot#>'{Input,Lessons}')='array' THEN jsonb_array_length(snap.snapshot#>'{Input,Lessons}') END,
			'curriculum_items',CASE WHEN jsonb_typeof(portable.payload->'curriculum_items')='array' THEN jsonb_array_length(portable.payload->'curriculum_items') END
		) END
	) END,
	'effective_weights',COALESCE(initial.effective_weights,NULLIF(j.result->'weights_snapshot','null'::jsonb)),
	'weight_profile_id',COALESCE(initial.weight_profile_id,j.weight_profile_id),
	'weight_profile_name',initial.weight_profile_name,'continuation_of',j.continuation_of,'attempt',j.attempt,
	'time_mode',CASE WHEN j.budget_seconds=0 THEN 'until_stopped' ELSE 'duration' END,
	'duration_seconds',NULLIF(j.budget_seconds,0),'created_at',j.created_at,
	'started_at',COALESCE(initial.first_started_at,j.started_at),'finished_at',j.finished_at,
	'schedule_id',j.schedule_id,'parent_schedule_id',COALESCE(initial.parent_schedule_id,j.continue_from_schedule_id),
	'result_version_id',version_link.id,
	'approval_state',CASE WHEN version_link.approved THEN 'approved' WHEN j.schedule_id IS NOT NULL THEN 'draft' ELSE 'not_applicable' END,
	'outcome',CASE WHEN j.started_at IS NOT NULL OR j.result IS NOT NULL THEN jsonb_build_object(
		'lessons',j.lessons,'placed',j.placed,'hard_violations',j.hard_violations,'soft_penalty',j.soft_penalty,
		'ready',j.result->'ready') END
)), j.seed
FROM schedule_jobs j
LEFT JOIN schedule_run_initial initial ON initial.job_id=j.id
LEFT JOIN planning_scenarios scenario ON scenario.id=j.scenario_id
LEFT JOIN users own ON own.id=COALESCE(scenario.owner_id,initial.owner_id)
LEFT JOIN schedules sch ON sch.id=j.schedule_id AND NOT sch.hidden_draft
LEFT JOIN dataset_versions version ON version.id=COALESCE(initial.dataset_version_id,sch.dataset_version_id,scenario.dataset_version_id)
LEFT JOIN dataset_snapshots snap ON snap.dataset_version_id=version.id
LEFT JOIN academic_periods period ON period.id=version.academic_period_id
LEFT JOIN dataset_documents doc ON doc.dataset_version_id=version.id AND doc.kind='portable_dataset'
LEFT JOIN source_document_versions portable ON portable.id=doc.document_version_id
LEFT JOIN LATERAL (
	SELECT v.id, (a.version_id IS NOT NULL) AS approved
	FROM planning_versions v LEFT JOIN planning_approvals a ON a.scenario_id=v.scenario_id AND a.version_id=v.id
	WHERE v.scenario_id=j.scenario_id AND v.schedule_id=j.schedule_id AND v.kind<>'preview'
	ORDER BY approved DESC,v.id LIMIT 1
) version_link ON true
LEFT JOIN LATERAL (
	SELECT event.actor_id,event.actor_type,event.actor_display_name
	FROM schedule_run_events event WHERE event.job_id=j.id AND event.kind='stopped'
	ORDER BY event.id LIMIT 1
) stop ON true
`

type scanner interface{ Scan(...any) error }

func readRun(row scanner) (Run, error) {
	var run Run
	var raw []byte
	var signed int64
	if err := row.Scan(&raw, &signed); err != nil {
		return run, err
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return run, err
	}
	seed := uint64(signed)
	run.SeedExact = strconv.FormatUint(seed, 10)
	if seed <= 1<<53-1 {
		run.Seed = &seed
	}
	return run, nil
}

// List paginates deterministically even when several attempts share a creation timestamp.
func List(ctx context.Context, st *store.Store, filter Filter) (Page, error) {
	page := Page{Runs: []Run{}}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	var before *time.Time
	if filter.Before != "" {
		var timestamp time.Time
		err := st.Pool().QueryRow(ctx, `SELECT created_at FROM schedule_jobs WHERE id=$1 AND ($2::bigint=0 OR scenario_id=$2)`,
			filter.Before, filter.ScenarioID).Scan(&timestamp)
		if errors.Is(err, pgx.ErrNoRows) {
			return page, ErrCursor
		}
		if err != nil {
			return page, err
		}
		before = &timestamp
	}
	rows, err := st.Pool().Query(ctx, runProjection+` WHERE ($1::bigint=0 OR j.scenario_id=$1)
		AND ($2::timestamptz IS NULL OR (j.created_at,j.id)<($2,$3))
		ORDER BY j.created_at DESC,j.id DESC LIMIT $4`, filter.ScenarioID, before, filter.Before, limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		run, err := readRun(rows)
		if err != nil {
			return page, err
		}
		page.Runs = append(page.Runs, run)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Runs) > limit {
		page.Runs = page.Runs[:limit]
		page.NextBefore = page.Runs[limit-1].ID
	}
	return page, nil
}

// Detail returns the run and its first page of events using the default page size.
func Detail(ctx context.Context, st *store.Store, id string) (RunDetail, error) {
	return DetailPage(ctx, st, id, "", 0)
}

// DetailPage returns the run and a bounded page of its events in chronological order.
func DetailPage(ctx context.Context, st *store.Store, id, before string, limit int) (RunDetail, error) {
	detail := RunDetail{Events: []Event{}}
	run, err := readRun(st.Pool().QueryRow(ctx, runProjection+` WHERE j.id=$1`, id))
	if err != nil {
		return detail, err
	}
	detail.Run = run
	first := Event{ID: id + ":queued", Kind: "queued", At: run.CreatedAt, Actor: run.Initiator,
		JobID: id, ScenarioID: run.ScenarioID, BeforeScheduleID: run.ParentScheduleID}
	if run.ContinuationOf != "" {
		first.Kind = "continued"
		first.Details, _ = json.Marshal(map[string]string{"continuation_of": run.ContinuationOf})
	}
	if before == "" {
		detail.Events = append(detail.Events, first)
		worker := &Actor{Type: "system", ID: "scheduler"}
		if run.StartedAt != nil {
			detail.Events = append(detail.Events, Event{ID: id + ":started", Kind: "started", At: *run.StartedAt,
				Actor: worker, JobID: id, ScenarioID: run.ScenarioID})
		}
		if run.FinishedAt != nil && (run.Status == "completed" || run.Status == "failed" || run.Status == "cancelled") {
			detail.Events = append(detail.Events, Event{ID: id + ":finished", Kind: run.Status, At: *run.FinishedAt,
				Actor: worker, JobID: id, ScenarioID: run.ScenarioID, BeforeScheduleID: run.ParentScheduleID,
				AfterScheduleID: run.ScheduleID})
		}
	}
	events, next, err := readEvents(ctx, st, run, before, limit)
	if err != nil {
		return detail, err
	}
	detail.Events = append(detail.Events, events...)
	detail.EventsTruncated = next != ""
	detail.NextEventsBefore = next
	sort.SliceStable(detail.Events, func(i, j int) bool {
		return detail.Events[i].At.Before(detail.Events[j].At)
	})
	return detail, nil
}
