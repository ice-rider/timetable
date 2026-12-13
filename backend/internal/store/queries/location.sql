-- name: SetLocationKind :exec
UPDATE curriculum_items SET location_kind=$2 WHERE id=$1;
