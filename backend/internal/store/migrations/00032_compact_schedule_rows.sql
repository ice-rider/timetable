-- +goose Up
-- A compacted schedule keeps its identity and metadata. Its assignment rows are
-- reconstructible from the immutable, hash-checked history state record.
CREATE TABLE compacted_schedule_states (
    schedule_id bigint PRIMARY KEY REFERENCES schedules(id),
    dataset_version_id bigint NOT NULL REFERENCES dataset_snapshots(dataset_version_id),
    record_id bigint NOT NULL REFERENCES planning_state_records(id),
    compacted_at timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementBegin
CREATE FUNCTION validate_compacted_schedule_state() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE schedule_dataset bigint; record_dataset bigint;
BEGIN
    SELECT dataset_version_id INTO STRICT schedule_dataset FROM schedules WHERE id=NEW.schedule_id;
    SELECT dataset_version_id INTO STRICT record_dataset FROM planning_state_records WHERE id=NEW.record_id;
    IF schedule_dataset IS DISTINCT FROM NEW.dataset_version_id OR record_dataset IS DISTINCT FROM NEW.dataset_version_id THEN
        RAISE EXCEPTION 'compacted schedule state belongs to another dataset version' USING ERRCODE='check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER compacted_schedule_state_dataset_guard BEFORE INSERT ON compacted_schedule_states
    FOR EACH ROW EXECUTE FUNCTION validate_compacted_schedule_state();

CREATE TRIGGER immutable_compacted_schedule_state BEFORE UPDATE OR DELETE ON compacted_schedule_states
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM compacted_schedule_states) THEN
        RAISE EXCEPTION 'cannot remove compacted schedule mappings';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER immutable_compacted_schedule_state ON compacted_schedule_states;
DROP TRIGGER compacted_schedule_state_dataset_guard ON compacted_schedule_states;
DROP FUNCTION validate_compacted_schedule_state();
DROP TABLE compacted_schedule_states;
