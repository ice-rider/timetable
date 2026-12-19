-- +goose Up
-- Only explicitly opened previews are retained. The periodically overwritten
-- schedule_jobs.preview remains the single live snapshot for polling.
CREATE TABLE pinned_job_previews (
    job_id text NOT NULL REFERENCES schedule_jobs(id),
    best_revision text NOT NULL CHECK (best_revision ~ '^[0-9a-f]{64}$'),
    version_id bigint NOT NULL UNIQUE REFERENCES planning_versions(id),
    preview jsonb NOT NULL,
    PRIMARY KEY (job_id,best_revision)
);
CREATE TRIGGER immutable_pinned_job_preview BEFORE UPDATE OR DELETE ON pinned_job_previews
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- +goose Down
DROP TABLE pinned_job_previews;
