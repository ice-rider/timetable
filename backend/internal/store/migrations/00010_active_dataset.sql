-- +goose Up
-- Only the working projection uses the legacy reference tables. Input snapshots
-- keep local identifiers and bell times together, independently of that projection.
CREATE TABLE dataset_snapshots (
    dataset_version_id bigint PRIMARY KEY REFERENCES dataset_versions(id),
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object')
);
CREATE TRIGGER protect_snapshot BEFORE UPDATE OR DELETE ON dataset_snapshots
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

CREATE TABLE active_dataset (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    dataset_version_id bigint REFERENCES dataset_snapshots(dataset_version_id)
);
INSERT INTO active_dataset DEFAULT VALUES;

ALTER TABLE schedules
    ADD COLUMN dataset_version_id bigint REFERENCES dataset_snapshots(dataset_version_id),
    ADD COLUMN archived boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT archived_version CHECK (NOT archived OR dataset_version_id IS NOT NULL);

CREATE TABLE archived_assignments (
    schedule_id bigint PRIMARY KEY REFERENCES schedules(id) ON DELETE CASCADE,
    placements jsonb NOT NULL CHECK (jsonb_typeof(placements) = 'array')
);

-- +goose StatementBegin
CREATE FUNCTION bind_schedule_input() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT dataset_version_id INTO NEW.dataset_version_id FROM active_dataset WHERE singleton FOR SHARE;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER bind_schedule_input BEFORE INSERT ON schedules
    FOR EACH ROW EXECUTE FUNCTION bind_schedule_input();

-- +goose StatementBegin
CREATE FUNCTION forbid_archived_placement() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT archived FROM schedules WHERE id = NEW.schedule_id FOR SHARE) THEN
        RAISE EXCEPTION 'archived schedule is read-only' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER forbid_archived_placement BEFORE INSERT OR UPDATE ON assignments
    FOR EACH ROW EXECUTE FUNCTION forbid_archived_placement();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM archived_assignments) THEN
        RAISE EXCEPTION 'cannot remove archived schedules';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER forbid_archived_placement ON assignments;
DROP FUNCTION forbid_archived_placement();
DROP TRIGGER bind_schedule_input ON schedules;
DROP FUNCTION bind_schedule_input();
DROP TABLE archived_assignments;
ALTER TABLE schedules DROP COLUMN archived, DROP COLUMN dataset_version_id;
DROP TABLE active_dataset, dataset_snapshots;
