-- +goose Up
CREATE TABLE dataset_issues (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    dataset_version_id bigint NOT NULL,
    source text NOT NULL,
    layer text NOT NULL,
    issue_key text NOT NULL,
    finding jsonb NOT NULL,
    active boolean NOT NULL DEFAULT true,
    FOREIGN KEY (dataset_version_id,source) REFERENCES dataset_documents(dataset_version_id,kind),
    UNIQUE(dataset_version_id,issue_key)
);
CREATE TABLE issue_decisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    issue_id bigint NOT NULL REFERENCES dataset_issues(id),
    author_id bigint NOT NULL REFERENCES users(id),
    mapping text NOT NULL CHECK(char_length(mapping) BETWEEN 1 AND 500),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX issue_decisions_history ON issue_decisions(issue_id,id DESC);
-- +goose Down
DROP TABLE issue_decisions, dataset_issues;
