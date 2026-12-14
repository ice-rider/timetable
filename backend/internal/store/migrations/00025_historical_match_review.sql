-- +goose Up
CREATE TABLE historical_sources (
 id bigserial PRIMARY KEY, name text NOT NULL, source_version text NOT NULL,
 dataset_version_id bigint NOT NULL REFERENCES dataset_versions(id), created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(name, source_version)
);
CREATE TABLE historical_matches (
 id bigserial PRIMARY KEY, source_id bigint NOT NULL REFERENCES historical_sources(id) ON DELETE CASCADE,
 historical_id text NOT NULL, historical jsonb NOT NULL, activity_id text,
 state text NOT NULL CHECK(state IN ('proposed','confirmed','unmatched','stale')),
 confidence double precision NOT NULL DEFAULT 0 CHECK(confidence BETWEEN 0 AND 1),
 manual boolean NOT NULL DEFAULT false, dataset_version_id bigint NOT NULL REFERENCES dataset_versions(id),
 provenance jsonb NOT NULL DEFAULT '{}'::jsonb, updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(source_id,historical_id)
);
CREATE INDEX historical_matches_confirmed ON historical_matches(dataset_version_id,activity_id) WHERE state='confirmed';
-- Any dataset activation invalidates prior links. Keep the version recorded on
-- each decision so reviewers can see which dataset it was made against.
-- +goose StatementBegin
CREATE FUNCTION stale_historical_matches_on_activation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.dataset_version_id IS DISTINCT FROM OLD.dataset_version_id THEN
  UPDATE historical_matches SET state=CASE WHEN state='confirmed' THEN 'stale' ELSE 'proposed' END,
    updated_at=now();
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER active_dataset_stales_history AFTER UPDATE OF dataset_version_id ON active_dataset
 FOR EACH ROW EXECUTE FUNCTION stale_historical_matches_on_activation();
-- +goose Down
DROP TRIGGER active_dataset_stales_history ON active_dataset;
DROP FUNCTION stale_historical_matches_on_activation();
DROP TABLE historical_matches;
DROP TABLE historical_sources;
