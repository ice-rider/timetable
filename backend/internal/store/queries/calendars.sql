-- name: ListGroupCalendars :many
SELECT key, payload FROM group_calendars ORDER BY key;

-- name: GetGroupCalendar :one
SELECT key, payload FROM group_calendars WHERE key = $1;

-- name: UpsertGroupCalendar :exec
INSERT INTO group_calendars (key, payload) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET payload = excluded.payload;
