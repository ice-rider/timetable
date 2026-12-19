-- +goose Up
-- The working settings affect new scenarios only; immutable input snapshots
-- and the course settings of already-created scenarios are never overwritten.
CREATE TABLE dataset_course_term_drafts (
    dataset_version_id bigint PRIMARY KEY REFERENCES dataset_versions(id),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    terms jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(terms) = 'object')
);

CREATE TABLE planning_course_terms (
    scenario_id bigint PRIMARY KEY REFERENCES planning_scenarios(id),
    draft_revision bigint NOT NULL CHECK (draft_revision >= 0),
    terms jsonb NOT NULL CHECK (jsonb_typeof(terms) = 'object')
);
CREATE TRIGGER immutable_planning_course_terms BEFORE UPDATE OR DELETE ON planning_course_terms
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- +goose Down
DROP TABLE planning_course_terms;
DROP TABLE dataset_course_term_drafts;
