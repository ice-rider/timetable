-- name: RotateSearchCheckpoint :exec
INSERT INTO search_checkpoints (job_id, latest)
VALUES ($1, $2)
ON CONFLICT (job_id) DO UPDATE SET
    previous = search_checkpoints.latest,
    latest = EXCLUDED.latest,
    updated_at = now();

-- name: ReadSearchCheckpoints :one
SELECT latest, previous FROM search_checkpoints WHERE job_id = $1;

-- name: TryOwnSearch :one
SELECT pg_try_advisory_xact_lock(hashtextextended(sqlc.arg(job_id)::text, 7419))::boolean;

-- name: RecoverableSearches :many
SELECT j.id FROM schedule_jobs j
LEFT JOIN search_checkpoints c ON j.id = c.job_id
WHERE (j.status = 'running' AND j.schedule_id IS NULL AND (c.job_id IS NOT NULL OR j.scenario_id IS NOT NULL))
   OR (j.status = 'queued' AND j.scenario_id IS NOT NULL)
ORDER BY j.created_at;

-- name: FinishSearch :execrows
UPDATE schedule_jobs SET schedule_id = $2, status = $3, finished_at = now(), updated_at = now()
WHERE id = $1 AND schedule_id IS NULL AND status = 'running';
