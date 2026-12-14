-- name: ListDatedTeacherBlocks :many
SELECT teacher_id, source, meeting_date::text AS date, period
FROM dated_teacher_blocks ORDER BY teacher_id, meeting_date, period, source;

-- name: ListDatedTeacherBlocksOf :many
SELECT source, meeting_date::text AS date, period FROM dated_teacher_blocks
WHERE teacher_id = $1 ORDER BY meeting_date, period, source;

-- name: ClearDatedTeacherBlockSource :exec
DELETE FROM dated_teacher_blocks WHERE source = $1;

-- name: ClearManualDatedTeacherBlocks :exec
DELETE FROM dated_teacher_blocks WHERE teacher_id = $1 AND source = 'manual';

-- name: AddDatedTeacherBlock :exec
INSERT INTO dated_teacher_blocks (teacher_id, source, meeting_date, period)
VALUES ($1, $2, sqlc.arg(date)::text::date, $3)
ON CONFLICT DO NOTHING;
