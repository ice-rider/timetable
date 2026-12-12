-- name: ListAdditionalTeachers :many
SELECT * FROM additional_teachers ORDER BY curriculum_item_id,position;

-- name: AdditionalTeachersOf :many
SELECT teacher_id FROM additional_teachers WHERE curriculum_item_id=$1 ORDER BY position;

-- name: ClearAdditionalTeachers :exec
DELETE FROM additional_teachers WHERE curriculum_item_id=$1;

-- name: AddTeacher :exec
INSERT INTO additional_teachers(curriculum_item_id,position,teacher_id) VALUES($1,$2,$3);
