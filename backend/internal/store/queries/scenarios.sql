-- name: InsertScenario :one
INSERT INTO planning_scenarios (owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
SELECT sqlc.arg(owner_id),sqlc.arg(request_id),sqlc.arg(name),sqlc.arg(dataset_version_id),w.id,w.weights,sqlc.arg(seed)
FROM weight_profiles w WHERE w.id=sqlc.arg(weight_profile_id)
ON CONFLICT (owner_id,request_id) DO NOTHING RETURNING id;

-- name: CreateScenarioRoot :one
INSERT INTO planning_versions (scenario_id,kind) VALUES ($1,'root') RETURNING id;

-- name: CreateScenarioVUCDayVersion :one
INSERT INTO planning_versions (scenario_id,parent_id,kind,vuc_day)
SELECT s.id,pv.id,'manual',sqlc.arg(vuc_day)::text
FROM planning_scenarios s
JOIN planning_versions pv ON pv.id=sqlc.arg(parent_version_id) AND pv.scenario_id=s.id AND pv.kind='root'
WHERE s.id=sqlc.arg(scenario_id) AND s.owner_id=sqlc.arg(owner_id)
  AND sqlc.arg(vuc_day)::text IN ('MO','TH')
RETURNING id,scenario_id,parent_id,kind,vuc_day;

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
SELECT v.id,v.scenario_id,v.kind,v.parent_id,v.vuc_day,v.layer,v.schedule_id,v.vuc_version_id,v.remaining_lesson_ids,v.warnings,v.complete,v.restored_from_version_id FROM planning_versions v
JOIN planning_scenarios s ON s.id=v.scenario_id
WHERE s.id=$1 AND s.owner_id=$2 ORDER BY v.id;
