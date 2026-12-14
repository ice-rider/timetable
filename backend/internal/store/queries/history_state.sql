-- name: ReadPlanningVersionState :one
-- The restore function verifies the SHA-256 of the materialized canonical state.
SELECT restore_planning_state(record.id) AS state,
       record.calendar_hash,
       record.content_hash,
       record.record_kind,
       record.delta_depth
FROM planning_version_states version_state
JOIN planning_state_records record ON record.id=version_state.record_id
WHERE version_state.version_id=$1;

-- name: ReadPlanningStateCheckpoint :one
SELECT restore_planning_state(record.id) AS state,
       record.calendar_hash,
       record.content_hash,
       record.record_kind,
       record.delta_depth
FROM planning_state_checkpoints checkpoint
JOIN planning_state_records record ON record.id=checkpoint.record_id
WHERE checkpoint.version_id=$1 AND checkpoint.reason=$2;
