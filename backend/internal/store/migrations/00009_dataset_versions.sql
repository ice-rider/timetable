-- +goose Up
-- Period labels are supplied by the dispatcher. No dates are inferred from hours.
CREATE TABLE academic_periods (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    label text NOT NULL UNIQUE CHECK (btrim(label) <> '')
);

CREATE TABLE source_document_versions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text NOT NULL CHECK (btrim(kind) <> ''),
    UNIQUE (id, kind),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE dataset_versions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    academic_period_id bigint NOT NULL REFERENCES academic_periods(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE dataset_documents (
    dataset_version_id bigint NOT NULL REFERENCES dataset_versions(id),
    document_version_id bigint NOT NULL,
    kind text NOT NULL,
    FOREIGN KEY (document_version_id, kind) REFERENCES source_document_versions(id, kind),
    PRIMARY KEY (dataset_version_id, kind)
);

-- +goose StatementBegin
CREATE FUNCTION immutable_dataset_record() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'dataset history is immutable' USING ERRCODE = '23514';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER protect_document BEFORE UPDATE OR DELETE ON source_document_versions
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();
CREATE TRIGGER protect_version BEFORE UPDATE OR DELETE ON dataset_versions
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();
CREATE TRIGGER protect_link BEFORE UPDATE OR DELETE ON dataset_documents
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- +goose Down
DROP TABLE dataset_documents, dataset_versions, source_document_versions, academic_periods;
DROP FUNCTION immutable_dataset_record();
