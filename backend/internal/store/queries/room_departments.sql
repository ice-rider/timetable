-- name: SetRoomSource :exec
UPDATE rooms SET source_department = $2, source_floor = $3, source_status = $4 WHERE id = $1;

-- name: ListRoomDepartments :many
SELECT r.*, b.name AS building_name, (c.building_name IS NOT NULL)::boolean AS confirmed,
    COALESCE(c.shared, false) AS shared,
    COALESCE(c.confirmed_source, '') AS confirmed_source,
    ARRAY(SELECT m.department_key FROM room_department_members m
          WHERE m.building_name = b.name AND m.room_name = r.name ORDER BY m.department_key)::text[] AS department_keys
FROM rooms r
JOIN buildings b ON b.id = r.building_id
LEFT JOIN room_department_confirmations c ON c.building_name = b.name AND c.room_name = r.name
ORDER BY b.name, r.name;

-- name: LockRoomDepartmentTarget :one
SELECT r.name AS room_name, b.name AS building_name, r.source_department
FROM rooms r JOIN buildings b ON b.id = r.building_id WHERE r.id = $1 FOR UPDATE OF r;

-- name: UpsertRoomDepartmentConfirmation :exec
INSERT INTO room_department_confirmations (building_name,room_name,shared,confirmed_source)
VALUES ($1,$2,$3,$4)
ON CONFLICT (building_name,room_name) DO UPDATE
SET shared = EXCLUDED.shared, confirmed_source = EXCLUDED.confirmed_source;

-- name: DeleteRoomDepartmentConfirmation :exec
DELETE FROM room_department_confirmations WHERE building_name = $1 AND room_name = $2;

-- name: ClearRoomDepartmentMembers :exec
DELETE FROM room_department_members WHERE building_name = $1 AND room_name = $2;

-- name: AddRoomDepartmentMember :exec
INSERT INTO room_department_members (building_name,room_name,department_key) VALUES ($1,$2,$3);
