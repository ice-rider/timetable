-- +goose Up
-- Seed reset is intentionally a DELETE-based operation: schedules are referenced by
-- immutable planning versions, so TRUNCATE would require erasing history or CASCADE.
-- +goose StatementBegin
CREATE FUNCTION reset_seed_data() RETURNS void LANGUAGE plpgsql AS $$
DECLARE table_name text; sequence_name text;
BEGIN
    LOCK TABLE planning_scenarios,planning_versions IN SHARE ROW EXCLUSIVE MODE;
    IF EXISTS (SELECT 1 FROM planning_versions) THEN
        RAISE EXCEPTION 'cannot replace seed data while immutable scenario history exists'
            USING ERRCODE='restrict_violation';
    END IF;

    DELETE FROM assignment_teachers;
    DELETE FROM additional_teachers;
    DELETE FROM assignment_audience;
    DELETE FROM assignments;
    DELETE FROM archived_assignments;
    DELETE FROM search_checkpoints;
    DELETE FROM schedule_jobs;
    DELETE FROM schedules;
    DELETE FROM curriculum_audience;
    DELETE FROM lessons;
    DELETE FROM curriculum_items;
    DELETE FROM room_availability;
    DELETE FROM teacher_availability;
    DELETE FROM rooms;
    DELETE FROM buildings;
    DELETE FROM room_types;
    DELETE FROM periods;
    DELETE FROM time_grid;

    FOREACH table_name IN ARRAY ARRAY['schedules','lessons','curriculum_items','rooms','buildings'] LOOP
        sequence_name := pg_get_serial_sequence(table_name,'id');
        IF sequence_name IS NOT NULL THEN
            PERFORM setval(sequence_name::regclass,1,false);
        END IF;
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION reset_seed_data();
