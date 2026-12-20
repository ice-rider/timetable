-- name: GetCompactedScheduleState :one
SELECT restore_planning_state(compacted.record_id)
FROM compacted_schedule_states compacted
WHERE compacted.schedule_id = $1;
