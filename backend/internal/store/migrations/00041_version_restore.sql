-- +goose Up
ALTER TABLE planning_versions DROP CONSTRAINT planning_versions_kind_check;
ALTER TABLE planning_versions
    ADD CONSTRAINT planning_versions_kind_check CHECK (kind IN ('root','result','manual','preview','layer','restore')),
    ADD COLUMN restored_from_version_id bigint,
    ADD CONSTRAINT planning_version_restore_source_fk
        FOREIGN KEY (scenario_id, restored_from_version_id) REFERENCES planning_versions(scenario_id,id),
    ADD CONSTRAINT planning_version_restore_source_check CHECK (
        (kind='restore') = (restored_from_version_id IS NOT NULL)
        AND (kind<>'restore' OR (restored_from_version_id<id AND schedule_id IS NOT NULL AND layer IS NOT NULL))
    );

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM planning_versions WHERE kind='restore') THEN
        RAISE EXCEPTION 'cannot remove immutable restore provenance while restored versions exist';
    END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE planning_versions
    DROP CONSTRAINT planning_version_restore_source_check,
    DROP CONSTRAINT planning_version_restore_source_fk,
    DROP COLUMN restored_from_version_id,
    DROP CONSTRAINT planning_versions_kind_check,
    ADD CONSTRAINT planning_versions_kind_check CHECK (kind IN ('root','result','manual','preview','layer'));
