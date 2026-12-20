-- name: LockIssueDataset :one
SELECT id FROM dataset_versions WHERE id=$1 FOR UPDATE;

-- name: IssueDataset :one
SELECT id FROM dataset_versions WHERE id=$1;

-- name: IssueDocument :one
SELECT document_version_id FROM dataset_documents WHERE dataset_version_id=$1 AND kind=$2;

-- name: CurrentIssues :many
SELECT i.id,i.finding,coalesce(d.mapping,'')::text AS mapping, coalesce(d.author_id,0)::bigint AS author_id
FROM dataset_issues i LEFT JOIN LATERAL (
 SELECT mapping,author_id FROM issue_decisions WHERE issue_id=i.id ORDER BY id DESC LIMIT 1
) d ON true
WHERE i.dataset_version_id=$1 AND i.active ORDER BY i.id;

-- name: ArchiveIssues :exec
UPDATE dataset_issues SET active=false WHERE dataset_version_id=$1 AND source=$2 AND layer=$3 AND active;

-- name: SaveIssue :exec
INSERT INTO dataset_issues(dataset_version_id,source,layer,issue_key,finding)
VALUES ($1,$2,$3,$4,$5)
ON CONFLICT(dataset_version_id,issue_key) DO UPDATE SET active=true,finding=excluded.finding;

-- name: ResolveIssue :one
INSERT INTO issue_decisions(issue_id,author_id,mapping)
SELECT id,sqlc.arg(author_id)::bigint,sqlc.arg(mapping)::text FROM dataset_issues
WHERE dataset_issues.id=$1 AND dataset_version_id=$2 AND active RETURNING id;
