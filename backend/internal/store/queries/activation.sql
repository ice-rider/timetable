-- name: LockActiveDataset :one
SELECT dataset_version_id FROM active_dataset WHERE singleton FOR UPDATE;

-- name: ShareActiveDataset :one
SELECT dataset_version_id FROM active_dataset WHERE singleton FOR SHARE;

-- name: SetActiveDataset :exec
UPDATE active_dataset SET dataset_version_id = $1 WHERE singleton;

-- name: PutDatasetSnapshot :exec
INSERT INTO dataset_snapshots (dataset_version_id, snapshot) VALUES ($1, $2);

-- name: GetDatasetSnapshot :one
SELECT snapshot FROM dataset_snapshots WHERE dataset_version_id = $1;

-- name: ArchiveSchedule :exec
UPDATE schedules SET archived = true, dataset_version_id = $2 WHERE id = $1;

-- name: PutArchivedAssignments :exec
INSERT INTO archived_assignments (schedule_id, placements) VALUES ($1, $2);

-- name: GetArchivedAssignments :one
SELECT placements FROM archived_assignments WHERE schedule_id = $1;

-- name: LockCurrentSchedules :many
SELECT id FROM schedules WHERE NOT archived AND NOT hidden_draft ORDER BY id FOR UPDATE;

-- name: HasLinkedUsers :one
SELECT EXISTS (SELECT FROM users WHERE teacher_id IS NOT NULL OR group_id IS NOT NULL);

-- name: HasRunningSearch :one
SELECT EXISTS (SELECT FROM schedule_jobs WHERE status IN ('running','queued'));

-- name: ClearActivePlacements :exec
DELETE FROM assignments;

-- name: ClearActiveCurriculum :exec
DELETE FROM curriculum_items;

-- name: ClearActiveRooms :exec
DELETE FROM rooms;

-- name: ClearActiveBuildings :exec
DELETE FROM buildings;

-- name: ClearActiveRoomTypes :exec
DELETE FROM room_types;

-- name: ClearActivePeriods :exec
DELETE FROM periods;

-- name: LockWorkingProjection :exec
LOCK TABLE additional_teachers, time_grid, periods, buildings, room_types, rooms, groups, subgroups, teachers,
    disciplines, teacher_availability, dated_teacher_blocks, teacher_departments, external_teacher_blocks, room_availability, curriculum_items, curriculum_audience,
    lessons, users IN SHARE ROW EXCLUSIVE MODE;

-- name: GetVersionPeriod :one
SELECT p.label FROM dataset_versions v JOIN academic_periods p ON p.id = v.academic_period_id
WHERE v.id = $1;

-- name: ProjectionMetadata :one
-- Preserve reference attributes not consumed by the solver, including legacy
-- rows created through CRUD before portable import existed.
SELECT jsonb_build_object(
    'buildings', (SELECT jsonb_agg(b ORDER BY b.id) FROM buildings b),
    'groups', (SELECT jsonb_agg(g ORDER BY g.id) FROM groups g),
    'subgroups', (SELECT jsonb_agg(s ORDER BY s.id) FROM subgroups s),
    'teachers', (SELECT jsonb_agg(t ORDER BY t.id) FROM teachers t),
    'room_types', (SELECT jsonb_agg(r ORDER BY r.code) FROM room_types r),
    'additional_teachers', (SELECT jsonb_agg(t ORDER BY t.curriculum_item_id,t.position) FROM additional_teachers t),
    'items', (SELECT jsonb_agg(i ORDER BY i.id) FROM curriculum_items i),
    'audience', (SELECT jsonb_agg(a ORDER BY a.curriculum_item_id,a.group_id,a.division,a.part) FROM curriculum_audience a)
)::jsonb;
