-- +goose Up
-- The legacy teacher_id is always position zero. Extra members retain import order.
CREATE TABLE additional_teachers (
    curriculum_item_id bigint NOT NULL REFERENCES curriculum_items(id) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position > 0),
    teacher_id bigint NOT NULL REFERENCES teachers(id),
    PRIMARY KEY(curriculum_item_id,position),
    UNIQUE(curriculum_item_id,teacher_id)
);
CREATE TABLE assignment_teachers (
    schedule_id bigint NOT NULL,
    lesson_id bigint NOT NULL,
    teacher_id bigint NOT NULL REFERENCES teachers(id),
    occupied int4multirange NOT NULL,
    PRIMARY KEY(schedule_id,lesson_id,teacher_id),
    FOREIGN KEY(schedule_id,lesson_id) REFERENCES assignments(schedule_id,lesson_id) ON DELETE CASCADE
);
INSERT INTO assignment_teachers
SELECT schedule_id,lesson_id,teacher_id,teaching_cells(day,period,parity,duration,weeks) FROM assignments;
ALTER TABLE assignment_teachers ADD CONSTRAINT team_teacher_no_overlap
    EXCLUDE USING gist(schedule_id WITH =,teacher_id WITH =,occupied WITH &&);

-- +goose StatementBegin
CREATE FUNCTION refresh_team_occupancy() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        DELETE FROM assignment_teachers WHERE schedule_id=OLD.schedule_id AND lesson_id=OLD.lesson_id;
    END IF;
    INSERT INTO assignment_teachers
    SELECT NEW.schedule_id,NEW.lesson_id,t.teacher_id,
           teaching_cells(NEW.day,NEW.period,NEW.parity,NEW.duration,NEW.weeks)
    FROM (
        SELECT NEW.teacher_id AS teacher_id
        UNION ALL
        SELECT a.teacher_id FROM additional_teachers a JOIN lessons l ON l.curriculum_item_id=a.curriculum_item_id
        WHERE l.id=NEW.lesson_id
    ) t;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER refresh_team_occupancy AFTER INSERT OR UPDATE ON assignments
    FOR EACH ROW EXECUTE FUNCTION refresh_team_occupancy();

-- +goose StatementBegin
CREATE FUNCTION refresh_team_lessons() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item bigint := coalesce(NEW.curriculum_item_id,OLD.curriculum_item_id);
BEGIN
    IF TG_OP <> 'DELETE' AND EXISTS (SELECT FROM curriculum_items WHERE id=item AND teacher_id=NEW.teacher_id) THEN
        RAISE EXCEPTION 'duplicate teacher' USING ERRCODE='23514';
    END IF;
    UPDATE assignments a SET teacher_id=a.teacher_id FROM lessons l
    WHERE l.id=a.lesson_id AND l.curriculum_item_id=item;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER refresh_team_lessons AFTER INSERT OR DELETE ON additional_teachers
    FOR EACH ROW EXECUTE FUNCTION refresh_team_lessons();

-- +goose Down
DROP TRIGGER refresh_team_lessons ON additional_teachers;
DROP FUNCTION refresh_team_lessons();
DROP TRIGGER refresh_team_occupancy ON assignments;
DROP FUNCTION refresh_team_occupancy();
DROP TABLE assignment_teachers,additional_teachers;
