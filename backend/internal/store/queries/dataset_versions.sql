-- name: EnsureAcademicPeriod :exec
INSERT INTO academic_periods (label) VALUES ($1) ON CONFLICT (label) DO NOTHING;

-- name: CreateDatasetVersion :one
INSERT INTO dataset_versions (academic_period_id)
SELECT id FROM academic_periods WHERE label = $1 RETURNING id;

-- name: CreateSourceDocumentVersion :one
INSERT INTO source_document_versions (kind, payload) VALUES ($1, $2) RETURNING id;

-- name: LinkDatasetDocument :exec
INSERT INTO dataset_documents (dataset_version_id, document_version_id, kind) VALUES ($1, $2, $3);

-- name: GetDatasetDocument :one
SELECT d.payload FROM source_document_versions d
JOIN dataset_documents l ON l.document_version_id = d.id
WHERE l.dataset_version_id = $1 AND d.kind = $2;
