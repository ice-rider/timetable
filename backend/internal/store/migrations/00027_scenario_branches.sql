-- +goose Up
-- A fork is a new scenario whose root points to an immutable node in its source
-- scenario. This gives each branch an independent layer state while preserving
-- shared history without copying schedules or assignments.
ALTER TABLE planning_versions
    DROP CONSTRAINT planning_versions_scenario_id_parent_id_fkey;
ALTER TABLE planning_versions
    ADD CONSTRAINT planning_versions_parent_id_fkey
    FOREIGN KEY (parent_id) REFERENCES planning_versions(id);

-- +goose StatementBegin
DO $$
DECLARE c record;
BEGIN
    FOR c IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'planning_versions'::regclass AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%kind = ''root''%parent_id%'
    LOOP
        EXECUTE format('ALTER TABLE planning_versions DROP CONSTRAINT %I', c.conname);
    END LOOP;
END;
$$;
-- +goose StatementEnd
ALTER TABLE planning_scenarios
    ADD COLUMN branch_parent_scenario_id bigint,
    ADD COLUMN branch_parent_version_id bigint,
    ADD CONSTRAINT planning_scenarios_branch_pair_check
        CHECK ((branch_parent_scenario_id IS NULL) = (branch_parent_version_id IS NULL)),
    ADD CONSTRAINT planning_scenarios_branch_parent_fk
        FOREIGN KEY (branch_parent_scenario_id, branch_parent_version_id)
        REFERENCES planning_versions(scenario_id, id);

-- +goose StatementBegin
CREATE FUNCTION validate_scenario_branch_dataset() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_dataset bigint;
        source_owner bigint;
BEGIN
    IF NEW.branch_parent_version_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT dataset_version_id,owner_id INTO source_dataset,source_owner
    FROM planning_scenarios WHERE id = NEW.branch_parent_scenario_id;
    IF source_dataset IS DISTINCT FROM NEW.dataset_version_id OR source_owner IS DISTINCT FROM NEW.owner_id THEN
        RAISE EXCEPTION 'branch must retain its source owner and dataset version' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER planning_scenario_branch_dataset
    BEFORE INSERT OR UPDATE OF dataset_version_id, branch_parent_scenario_id, branch_parent_version_id
    ON planning_scenarios FOR EACH ROW EXECUTE FUNCTION validate_scenario_branch_dataset();

-- +goose StatementBegin
CREATE FUNCTION protect_scenario_branch_lineage() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.branch_parent_scenario_id IS DISTINCT FROM NEW.branch_parent_scenario_id
       OR OLD.branch_parent_version_id IS DISTINCT FROM NEW.branch_parent_version_id
       OR OLD.dataset_version_id IS DISTINCT FROM NEW.dataset_version_id THEN
        RAISE EXCEPTION 'scenario branch lineage is immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER immutable_scenario_branch_lineage
    BEFORE UPDATE ON planning_scenarios FOR EACH ROW EXECUTE FUNCTION protect_scenario_branch_lineage();

-- +goose StatementBegin
CREATE FUNCTION validate_branch_root_parent() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_version bigint;
BEGIN
    IF NEW.kind <> 'root' THEN RETURN NEW; END IF;
    SELECT branch_parent_version_id INTO source_version FROM planning_scenarios WHERE id=NEW.scenario_id;
    IF source_version IS NOT NULL AND NEW.parent_id IS DISTINCT FROM source_version THEN
        RAISE EXCEPTION 'branch root must point to its declared source version' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER planning_branch_root_parent
    BEFORE INSERT ON planning_versions FOR EACH ROW EXECUTE FUNCTION validate_branch_root_parent();

CREATE TABLE planning_approvals (
	scenario_id bigint NOT NULL REFERENCES planning_scenarios(id),
    version_id bigint NOT NULL,
    approved_by bigint NOT NULL REFERENCES users(id),
    approved_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (scenario_id, version_id),
    FOREIGN KEY (scenario_id, version_id) REFERENCES planning_versions(scenario_id, id)
);
CREATE TRIGGER immutable_planning_approval BEFORE UPDATE OR DELETE ON planning_approvals
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- +goose Down
-- Never discard branch ancestry or approvals during rollback. Once either is
-- present, operators must export/resolve that state before rolling back schema.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM planning_scenarios WHERE branch_parent_version_id IS NOT NULL)
       OR EXISTS (SELECT 1 FROM planning_approvals) THEN
        RAISE EXCEPTION 'cannot roll back scenario branches while branch or approval data exists';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE planning_approvals;
DROP TRIGGER planning_branch_root_parent ON planning_versions;
DROP FUNCTION validate_branch_root_parent();
DROP TRIGGER immutable_scenario_branch_lineage ON planning_scenarios;
DROP FUNCTION protect_scenario_branch_lineage();
DROP TRIGGER planning_scenario_branch_dataset ON planning_scenarios;
DROP FUNCTION validate_scenario_branch_dataset();
ALTER TABLE planning_scenarios
    DROP CONSTRAINT planning_scenarios_branch_parent_fk,
    DROP CONSTRAINT planning_scenarios_branch_pair_check,
    DROP COLUMN branch_parent_version_id,
    DROP COLUMN branch_parent_scenario_id;
ALTER TABLE planning_versions DROP CONSTRAINT planning_versions_parent_id_fkey;
ALTER TABLE planning_versions
    ADD CONSTRAINT planning_versions_scenario_id_parent_id_fkey
    FOREIGN KEY (scenario_id, parent_id) REFERENCES planning_versions(scenario_id, id);
ALTER TABLE planning_versions
    ADD CONSTRAINT planning_versions_check CHECK ((kind = 'root') = (parent_id IS NULL));
