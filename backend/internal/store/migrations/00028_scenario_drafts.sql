-- +goose Up
-- The current version pointer is the branch-local head, including manual draft commits.
ALTER TABLE planning_layer_state ADD COLUMN current_version_id bigint REFERENCES planning_versions(id);
UPDATE planning_layer_state st
SET current_version_id = (
    SELECT v.id FROM planning_versions v
    WHERE v.scenario_id=st.scenario_id
    ORDER BY v.id DESC LIMIT 1
);
ALTER TABLE planning_layer_state ALTER COLUMN current_version_id SET NOT NULL;

-- Draft edits stay in one mutable row; only explicit commit creates a history version.
ALTER TABLE planning_drafts
    ADD COLUMN base_schedule_id bigint REFERENCES schedules(id),
    ADD COLUMN operations jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN cursor integer NOT NULL DEFAULT 0 CHECK (cursor >= 0);

-- Manual versions may be appended multiple times within a layer; only canonical layer nodes
-- are unique per scenario/layer.
DROP INDEX one_layer_version_per_scenario;
CREATE UNIQUE INDEX one_layer_version_per_scenario ON planning_versions(scenario_id,layer)
    WHERE layer IS NOT NULL AND kind='layer';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM planning_versions WHERE layer IS NOT NULL GROUP BY scenario_id,layer HAVING count(*)>1) THEN
        RAISE EXCEPTION 'manual layer versions prevent restoring unique layer index';
    END IF;
    IF EXISTS (SELECT 1 FROM planning_drafts) THEN
        RAISE EXCEPTION 'non-empty planning drafts prevent dropping draft state';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP INDEX one_layer_version_per_scenario;
CREATE UNIQUE INDEX one_layer_version_per_scenario ON planning_versions(scenario_id,layer) WHERE layer IS NOT NULL;
ALTER TABLE planning_drafts DROP COLUMN cursor, DROP COLUMN operations, DROP COLUMN base_schedule_id;
ALTER TABLE planning_layer_state DROP COLUMN current_version_id;
