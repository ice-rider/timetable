-- +goose Up
-- Existing jobs deliberately have no initiator row. A schedule owner is never
-- used as a substitute for the person/agent who actually requested a run.
CREATE TABLE schedule_run_initial (
    job_id text PRIMARY KEY REFERENCES schedule_jobs(id) ON DELETE CASCADE,
    owner_id bigint REFERENCES users(id),
    initiator_type text,
    initiator_id text,
    initiator_display_name text,
    parent_schedule_id bigint REFERENCES schedules(id) ON DELETE SET NULL,
    base_version_id bigint REFERENCES planning_versions(id),
    dataset_version_id bigint REFERENCES dataset_snapshots(dataset_version_id),
    first_started_at timestamptz,
    initialized_at timestamptz,
    effective_weights jsonb,
    weight_profile_id bigint,
    weight_profile_name text,
    CHECK ((initiator_type IS NULL) = (initiator_id IS NULL)),
    CHECK (effective_weights IS NULL OR jsonb_typeof(effective_weights) = 'object')
);

CREATE TABLE schedule_run_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT clock_timestamp(),
    kind text NOT NULL CHECK (kind IN ('stopped','draft_move','draft_undo','draft_redo','draft_reject','layer_advanced','preview')),
    job_id text REFERENCES schedule_jobs(id) ON DELETE CASCADE,
    scenario_id bigint REFERENCES planning_scenarios(id),
    actor_type text,
    actor_id text,
    actor_display_name text,
    before_schedule_id bigint,
    after_schedule_id bigint,
    before_version_id bigint REFERENCES planning_versions(id),
    after_version_id bigint REFERENCES planning_versions(id),
    draft_revision bigint,
    details jsonb,
    CHECK (job_id IS NOT NULL OR scenario_id IS NOT NULL),
    CHECK ((actor_type IS NULL) = (actor_id IS NULL)),
    CHECK (details IS NULL OR jsonb_typeof(details) = 'object')
);
CREATE INDEX schedule_run_events_by_job ON schedule_run_events(job_id,at,id);
CREATE INDEX schedule_run_events_by_scenario ON schedule_run_events(scenario_id,at,id);
CREATE INDEX schedule_jobs_runs_order ON schedule_jobs(created_at DESC,id DESC);
CREATE INDEX schedule_jobs_scenario_runs_order ON schedule_jobs(scenario_id,created_at DESC,id DESC);
CREATE UNIQUE INDEX one_explicit_stop_per_job ON schedule_run_events(job_id) WHERE kind='stopped';

-- +goose Down
DROP INDEX schedule_jobs_scenario_runs_order, schedule_jobs_runs_order;
DROP TABLE schedule_run_events, schedule_run_initial;
