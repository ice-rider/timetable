-- +goose Up
ALTER TABLE planning_versions DROP CONSTRAINT planning_versions_kind_check;
ALTER TABLE planning_versions ADD CONSTRAINT planning_versions_kind_check
    CHECK (kind IN ('root','result','manual','preview','layer'));
ALTER TABLE schedule_jobs ADD COLUMN cancel_requested boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE schedule_jobs DROP COLUMN cancel_requested;
-- Layer versions are immutable history, so keep the widened kind constraint on rollback.
