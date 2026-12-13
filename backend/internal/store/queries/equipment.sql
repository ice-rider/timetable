-- name: SetRoomEquipment :exec
UPDATE rooms SET equipment = $2 WHERE id = $1;

-- name: SetRequiredEquipment :exec
UPDATE curriculum_items SET required_equipment = $2 WHERE id = $1;
