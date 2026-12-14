-- +goose Up
-- Canonical layer nodes may repeat on separate VUC-rooted branches.
DROP INDEX one_layer_version_per_scenario;
CREATE UNIQUE INDEX one_layer_version_per_scenario ON planning_versions(scenario_id,parent_id,layer)
    WHERE layer IS NOT NULL AND kind='layer';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM planning_versions WHERE layer IS NOT NULL AND kind='layer'
        GROUP BY scenario_id,layer HAVING count(*)>1
    ) THEN
        RAISE EXCEPTION 'multiple branch layer versions prevent restoring scenario-wide layer uniqueness';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP INDEX one_layer_version_per_scenario;
CREATE UNIQUE INDEX one_layer_version_per_scenario ON planning_versions(scenario_id,layer)
    WHERE layer IS NOT NULL AND kind='layer';
