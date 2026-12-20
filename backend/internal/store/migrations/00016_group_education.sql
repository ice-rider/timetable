-- +goose Up
ALTER TABLE groups
 DROP CONSTRAINT groups_course_check,
 ADD CONSTRAINT groups_course_check CHECK (course BETWEEN 0 AND 6),
 ADD COLUMN study_form text NOT NULL DEFAULT '' CHECK(study_form IN ('','full_time','part_time','correspondence')),
 ADD COLUMN education_level text NOT NULL DEFAULT '' CHECK(education_level IN ('','bachelor','specialist','master')),
 ADD COLUMN program text NOT NULL DEFAULT '',
 ADD COLUMN faculty text NOT NULL DEFAULT '',
 ADD COLUMN department_key text NOT NULL DEFAULT '',
 ADD COLUMN calendar_key text NOT NULL DEFAULT '';

-- +goose Down
-- Resolve unknown courses before reverting to a schema that cannot represent them.
ALTER TABLE groups
 DROP CONSTRAINT groups_course_check,
 ADD CONSTRAINT groups_course_check CHECK (course BETWEEN 1 AND 6),
 DROP COLUMN study_form, DROP COLUMN education_level, DROP COLUMN program,
 DROP COLUMN faculty, DROP COLUMN department_key, DROP COLUMN calendar_key;
