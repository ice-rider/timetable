-- name: InsertScenario :one
INSERT INTO planning_scenarios (owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
SELECT sqlc.arg(owner_id),sqlc.arg(request_id),sqlc.arg(name),sqlc.arg(dataset_version_id),w.id,w.weights,sqlc.arg(seed)
FROM weight_profiles w WHERE w.id=sqlc.arg(weight_profile_id)
ON CONFLICT (owner_id,request_id) DO NOTHING RETURNING id;

-- name: CreateScenarioRoot :one
INSERT INTO planning_versions (scenario_id,kind) VALUES ($1,'root') RETURNING id;

-- name: GetScenarioByRequest :one
SELECT id FROM planning_scenarios WHERE owner_id=$1 AND request_id=$2;

-- name: ReadScenario :one
SELECT s.id,s.name,s.dataset_version_id,p.label AS academic_period,s.weight_profile_id,s.seed,r.id AS root_version_id
FROM planning_scenarios s
JOIN dataset_versions d ON d.id=s.dataset_version_id
JOIN academic_periods p ON p.id=d.academic_period_id
JOIN planning_versions r ON r.scenario_id=s.id AND r.kind='root'
WHERE s.id=$1 AND s.owner_id=$2;

-- name: ListScenarioVersions :many
SELECT v.id,v.scenario_id,v.kind FROM planning_versions v
JOIN planning_scenarios s ON s.id=v.scenario_id
WHERE s.id=$1 AND s.owner_id=$2 ORDER BY v.id;
