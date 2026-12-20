-- +goose Up
ALTER TABLE schedules ADD COLUMN hidden_draft boolean NOT NULL DEFAULT false;
ALTER TABLE planning_drafts ADD COLUMN materialized_schedule_id bigint REFERENCES schedules(id) ON DELETE SET NULL;

CREATE INDEX hidden_draft_schedules_idx ON schedules(id) WHERE hidden_draft;

-- Draft-only schedules are deleted with their owning mutable draft. A committed draft
-- clears the link before deleting the draft so its schedule can be promoted in place.
-- +goose StatementBegin
CREATE FUNCTION delete_materialized_draft_schedule() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.materialized_schedule_id IS NOT NULL THEN
        DELETE FROM schedules WHERE id=OLD.materialized_schedule_id AND hidden_draft;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER delete_materialized_draft_schedule_after_delete
    AFTER DELETE ON planning_drafts FOR EACH ROW EXECUTE FUNCTION delete_materialized_draft_schedule();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM schedules WHERE hidden_draft) THEN
        RAISE EXCEPTION 'cannot remove materialized draft schedules';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER delete_materialized_draft_schedule_after_delete ON planning_drafts;
DROP FUNCTION delete_materialized_draft_schedule();
DROP INDEX hidden_draft_schedules_idx;
ALTER TABLE planning_drafts DROP COLUMN materialized_schedule_id;
ALTER TABLE schedules DROP COLUMN hidden_draft;
