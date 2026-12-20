-- +goose Up
ALTER TABLE schedule_jobs ADD COLUMN layer text CHECK (layer IN ('full_time','full_time_part_time','all_forms'));

ALTER TABLE planning_versions
    ADD COLUMN layer text CHECK (layer IN ('full_time','full_time_part_time','all_forms')),
    ADD COLUMN schedule_id bigint REFERENCES schedules(id),
    ADD COLUMN vuc_version_id bigint REFERENCES planning_versions(id),
    ADD COLUMN remaining_lesson_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN warnings jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN complete boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX one_layer_version_per_scenario ON planning_versions(scenario_id,layer) WHERE layer IS NOT NULL;

CREATE TABLE planning_layer_state (
    scenario_id bigint PRIMARY KEY REFERENCES planning_scenarios(id),
    current_layer text NOT NULL DEFAULT 'full_time' CHECK (current_layer IN ('full_time','full_time_part_time','all_forms','complete')),
    active_job_id text REFERENCES schedule_jobs(id) ON DELETE SET NULL,
    parent_schedule_id bigint REFERENCES schedules(id),
    vuc_version_id bigint REFERENCES planning_versions(id),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO planning_layer_state (scenario_id)
SELECT id FROM planning_scenarios
ON CONFLICT (scenario_id) DO NOTHING;

-- +goose Down
DROP TABLE planning_layer_state;
DROP INDEX one_layer_version_per_scenario;
ALTER TABLE planning_versions
    DROP COLUMN complete,
    DROP COLUMN warnings,
    DROP COLUMN remaining_lesson_ids,
    DROP COLUMN vuc_version_id,
    DROP COLUMN schedule_id,
    DROP COLUMN layer;
ALTER TABLE schedule_jobs DROP COLUMN layer;
