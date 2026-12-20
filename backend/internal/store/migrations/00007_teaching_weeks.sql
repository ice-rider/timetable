-- +goose Up
ALTER TABLE curriculum_items ADD COLUMN semester_hours integer CHECK (semester_hours > 0);
ALTER TABLE schedules ADD COLUMN teaching_calendar jsonb;
ALTER TABLE assignments
    ADD COLUMN duration smallint NOT NULL DEFAULT 1 CHECK (duration BETWEEN 1 AND 16 AND period + duration <= 17),
    ADD COLUMN weeks bigint NOT NULL DEFAULT 0 CHECK (weeks BETWEEN 0 AND (1::bigint << 52) - 1),
    ADD COLUMN alternating_with bigint REFERENCES lessons(id) ON DELETE CASCADE,
    ADD CHECK (weeks <> 0 OR (duration = 1 AND alternating_with IS NULL)),
    ADD CHECK (alternating_with IS DISTINCT FROM lesson_id);

-- A multirange records the actual occupied pairs in each teaching week. Legacy
-- patterns expand across all supported weeks, using their original parity.
-- +goose StatementBegin
CREATE FUNCTION teaching_cells(d smallint, p smallint, parity parity, duration smallint, weeks bigint)
RETURNS int4multirange LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT range_agg(int4range(w * 112 + d * 16 + p - 1, w * 112 + d * 16 + p - 1 + duration))
    FROM generate_series(0, 51) AS w
    WHERE CASE WHEN weeks <> 0 THEN (weeks & (1::bigint << w)) <> 0
          ELSE parity = 'every' OR (w % 2 = 0 AND parity = 'odd') OR (w % 2 = 1 AND parity = 'even') END;
$$;
-- +goose StatementEnd

ALTER TABLE assignments DROP CONSTRAINT assignments_teacher_no_overlap, DROP CONSTRAINT assignments_room_no_overlap;
DROP TRIGGER assignments_before_write ON assignments;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION assignments_before_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    is_biweekly boolean;
BEGIN
    SELECT l.biweekly, ci.teacher_id INTO is_biweekly, NEW.teacher_id
    FROM lessons l JOIN curriculum_items ci ON ci.id = l.curriculum_item_id WHERE l.id = NEW.lesson_id;
    IF NEW.weeks = 0 AND is_biweekly <> (NEW.parity <> 'every') THEN
        RAISE EXCEPTION 'parity does not match lesson' USING ERRCODE = 'check_violation', CONSTRAINT = 'assignments_parity_matches_lesson';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER assignments_before_write BEFORE INSERT OR UPDATE OF lesson_id, parity, weeks ON assignments
    FOR EACH ROW EXECUTE FUNCTION assignments_before_write();
ALTER TABLE assignments
    ADD CONSTRAINT assignments_teacher_no_overlap EXCLUDE USING gist
        (schedule_id WITH =, teacher_id WITH =, (teaching_cells(day, period, parity, duration, weeks)) WITH &&),
    ADD CONSTRAINT assignments_room_no_overlap EXCLUDE USING gist
        (schedule_id WITH =, room_id WITH =, (teaching_cells(day, period, parity, duration, weeks)) WITH &&) WHERE (room_id IS NOT NULL);

ALTER TABLE assignment_audience DROP CONSTRAINT assignments_group_no_overlap, DROP COLUMN cells;
ALTER TABLE assignment_audience ADD COLUMN teaching_cells int4multirange;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refresh_assignment_audience(p_schedule bigint, p_lesson bigint) RETURNS void
LANGUAGE sql AS $$
    DELETE FROM assignment_audience WHERE schedule_id = p_schedule AND lesson_id = p_lesson;
    INSERT INTO assignment_audience (schedule_id, lesson_id, group_id, division, part, box, teaching_cells)
    SELECT a.schedule_id, a.lesson_id, ca.group_id, ca.division, ca.part,
           audience_box(ca.group_id, ca.division, ca.part), teaching_cells(a.day, a.period, a.parity, a.duration, a.weeks)
    FROM assignments a
    JOIN lessons l ON l.id = a.lesson_id
    JOIN curriculum_audience ca ON ca.curriculum_item_id = l.curriculum_item_id
    WHERE a.schedule_id = p_schedule AND a.lesson_id = p_lesson;
$$;
-- +goose StatementEnd
SELECT refresh_assignment_audience(schedule_id, lesson_id) FROM assignments;
ALTER TABLE assignment_audience ALTER COLUMN teaching_cells SET NOT NULL;
ALTER TABLE assignment_audience ADD CONSTRAINT assignments_group_no_overlap
    EXCLUDE USING gist (schedule_id WITH =, group_id WITH =, teaching_cells WITH &&, box WITH &&);

-- Reciprocal links are written together by generation and editing transactions.
-- +goose StatementBegin
CREATE FUNCTION check_alternating_assignment() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    sid bigint := COALESCE(NEW.schedule_id, OLD.schedule_id);
    lid bigint := COALESCE(NEW.lesson_id, OLD.lesson_id);
BEGIN
    IF EXISTS (
        SELECT FROM assignments a
        LEFT JOIN assignments b ON b.schedule_id = a.schedule_id AND b.lesson_id = a.alternating_with
        WHERE a.schedule_id = sid AND a.alternating_with IS NOT NULL
          AND (a.lesson_id = lid OR a.alternating_with = lid)
          AND (b.alternating_with IS DISTINCT FROM a.lesson_id OR a.day <> b.day
               OR a.period <> b.period OR a.duration <> b.duration OR (a.weeks & b.weeks) <> 0)
    ) THEN
        RAISE EXCEPTION 'alternating assignments require a shared slot and distinct weeks'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'assignments_alternating_slot';
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER assignments_alternating_slot
    AFTER INSERT OR UPDATE OR DELETE ON assignments DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_alternating_assignment();

-- +goose Down
-- Legacy constraints cannot represent schedules stored with exact weeks.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM assignments WHERE weeks <> 0) THEN
        RAISE EXCEPTION 'remove or archive exact-week schedules before downgrading';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER assignments_alternating_slot ON assignments;
DROP FUNCTION check_alternating_assignment();
ALTER TABLE assignment_audience DROP CONSTRAINT assignments_group_no_overlap, DROP COLUMN teaching_cells;
ALTER TABLE assignment_audience ADD COLUMN cells int4range;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refresh_assignment_audience(p_schedule bigint, p_lesson bigint) RETURNS void
LANGUAGE sql AS $$
    DELETE FROM assignment_audience WHERE schedule_id = p_schedule AND lesson_id = p_lesson;
    INSERT INTO assignment_audience (schedule_id, lesson_id, group_id, division, part, box, cells)
    SELECT a.schedule_id, a.lesson_id, ca.group_id, ca.division, ca.part,
           audience_box(ca.group_id, ca.division, ca.part), a.cells
    FROM assignments a
    JOIN lessons l ON l.id = a.lesson_id
    JOIN curriculum_audience ca ON ca.curriculum_item_id = l.curriculum_item_id
    WHERE a.schedule_id = p_schedule AND a.lesson_id = p_lesson;
$$;
-- +goose StatementEnd
SELECT refresh_assignment_audience(schedule_id, lesson_id) FROM assignments;
ALTER TABLE assignment_audience ALTER COLUMN cells SET NOT NULL;
ALTER TABLE assignment_audience ADD CONSTRAINT assignments_group_no_overlap
    EXCLUDE USING gist (schedule_id WITH =, group_id WITH =, cells WITH &&, box WITH &&);
DROP TRIGGER assignments_before_write ON assignments;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION assignments_before_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    is_biweekly boolean;
BEGIN
    SELECT l.biweekly, ci.teacher_id INTO is_biweekly, NEW.teacher_id
    FROM lessons l JOIN curriculum_items ci ON ci.id = l.curriculum_item_id WHERE l.id = NEW.lesson_id;
    IF is_biweekly <> (NEW.parity <> 'every') THEN
        RAISE EXCEPTION 'parity does not match lesson' USING ERRCODE = 'check_violation', CONSTRAINT = 'assignments_parity_matches_lesson';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER assignments_before_write BEFORE INSERT OR UPDATE OF lesson_id, parity ON assignments
    FOR EACH ROW EXECUTE FUNCTION assignments_before_write();
ALTER TABLE assignments DROP CONSTRAINT assignments_teacher_no_overlap, DROP CONSTRAINT assignments_room_no_overlap,
    DROP COLUMN duration, DROP COLUMN weeks, DROP COLUMN alternating_with;
ALTER TABLE assignments
    ADD CONSTRAINT assignments_teacher_no_overlap EXCLUDE USING gist
        (schedule_id WITH =, teacher_id WITH =, cells WITH &&),
    ADD CONSTRAINT assignments_room_no_overlap EXCLUDE USING gist
        (schedule_id WITH =, room_id WITH =, cells WITH &&) WHERE (room_id IS NOT NULL);
DROP FUNCTION teaching_cells(smallint, smallint, parity, smallint, bigint);
ALTER TABLE schedules DROP COLUMN teaching_calendar;
ALTER TABLE curriculum_items DROP COLUMN semester_hours;
