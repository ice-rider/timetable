-- +goose Up
CREATE TABLE planning_scenarios (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id bigint NOT NULL REFERENCES users(id),
    request_id text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 120),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    dataset_version_id bigint NOT NULL REFERENCES dataset_snapshots(dataset_version_id),
    weight_profile_id bigint NOT NULL REFERENCES weight_profiles(id),
    weights_snapshot jsonb NOT NULL,
    seed bigint NOT NULL CHECK (seed BETWEEN 0 AND 9007199254740991),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id,request_id)
);

CREATE TABLE planning_versions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    scenario_id bigint NOT NULL REFERENCES planning_scenarios(id),
    parent_id bigint,
    kind text NOT NULL CHECK (kind IN ('root','result','manual','preview')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (scenario_id,id),
    FOREIGN KEY (scenario_id,parent_id) REFERENCES planning_versions(scenario_id,id),
    CHECK ((kind = 'root') = (parent_id IS NULL))
);
CREATE UNIQUE INDEX one_scenario_root ON planning_versions(scenario_id) WHERE kind='root';
CREATE TRIGGER immutable_history BEFORE UPDATE OR DELETE ON planning_versions
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- A draft is mutable and is never counted as a committed history version.
CREATE TABLE planning_drafts (
    scenario_id bigint PRIMARY KEY REFERENCES planning_scenarios(id),
    base_version_id bigint NOT NULL,
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    changes jsonb NOT NULL DEFAULT '[]'::jsonb,
    FOREIGN KEY (scenario_id,base_version_id) REFERENCES planning_versions(scenario_id,id)
);
ALTER TABLE schedule_jobs ADD COLUMN scenario_id bigint REFERENCES planning_scenarios(id);

-- +goose Down
ALTER TABLE schedule_jobs DROP COLUMN scenario_id;
DROP TABLE planning_drafts, planning_versions, planning_scenarios;
