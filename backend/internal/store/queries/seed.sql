-- name: TruncateSeedData :exec
SELECT reset_seed_data();

-- name: DeleteSeedGroups :exec
DELETE FROM groups;

-- name: DeleteSeedTeachers :exec
DELETE FROM teachers;

-- name: DeleteSeedDisciplines :exec
DELETE FROM disciplines;

-- name: ResetSeedGroupIDs :exec
ALTER TABLE groups ALTER COLUMN id RESTART WITH 1;

-- name: ResetSeedSubgroupIDs :exec
ALTER TABLE subgroups ALTER COLUMN id RESTART WITH 1;

-- name: ResetSeedTeacherIDs :exec
ALTER TABLE teachers ALTER COLUMN id RESTART WITH 1;

-- name: ResetSeedDisciplineIDs :exec
ALTER TABLE disciplines ALTER COLUMN id RESTART WITH 1;

-- name: SetCurriculumSemesterHours :exec
UPDATE curriculum_items SET semester_hours = $2 WHERE id = $1;

-- name: SetCurriculumPreferences :exec
UPDATE curriculum_items SET preferred_slots = $2, display_room = $3 WHERE id = $1;
