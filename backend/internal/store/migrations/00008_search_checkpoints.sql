-- +goose Up
-- One row per job. A single UPSERT rotates both copies atomically.
CREATE TABLE search_checkpoints (
    job_id text PRIMARY KEY REFERENCES schedule_jobs(id) ON DELETE CASCADE,
    latest bytea NOT NULL,
    previous bytea,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE search_checkpoints;
