package runs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

const maxRunEvents = 500

// Related history is intentionally not the entire scenario. Two attempts
// rooted at the same scenario version must not borrow one another's events.
const timelineQuery = `
WITH RECURSIVE linked(id,scenario_id,parent_id,kind,schedule_id,created_at) AS (
	SELECT v.id,v.scenario_id,v.parent_id,v.kind,v.schedule_id,v.created_at
	FROM planning_versions v WHERE v.scenario_id=$2 AND (
		v.schedule_id=$3
		OR EXISTS(SELECT 1 FROM pinned_job_previews p WHERE p.version_id=v.id AND p.job_id=$1)
		OR EXISTS(SELECT 1 FROM audit_log audit WHERE audit.entity='planning_version' AND audit.entity_id=v.id::text
			AND audit.reason='commit manual schedule draft' AND $3>0 AND audit.diff->>'base_schedule_id'=$3::text)
	)
	UNION
	SELECT v.id,v.scenario_id,v.parent_id,v.kind,v.schedule_id,v.created_at
	FROM planning_versions v JOIN linked parent ON v.parent_id=parent.id AND v.scenario_id=parent.scenario_id
), explicit_events AS (
	SELECT e.at, 'event:'||e.id AS event_id, jsonb_build_object(
		'id','event:'||e.id,'at',e.at,'kind',e.kind,'job_id',COALESCE(e.job_id,$1),
		'scenario_id',e.scenario_id,'before_schedule_id',e.before_schedule_id,'after_schedule_id',e.after_schedule_id,
		'before_version_id',e.before_version_id,'after_version_id',e.after_version_id,'draft_revision',e.draft_revision,
		'details',e.details,'actor',CASE WHEN e.actor_id IS NOT NULL THEN jsonb_build_object(
			'type',CASE e.actor_type WHEN 'ai_agent' THEN 'agent' WHEN 'solver' THEN 'system' ELSE 'human' END,
			'id',e.actor_id,'display_name',e.actor_display_name) END
	) AS event
	FROM schedule_run_events e
	WHERE e.job_id=$1 OR (e.job_id IS NULL AND e.scenario_id=$2 AND ($3 IN (e.before_schedule_id,e.after_schedule_id)
		OR EXISTS (SELECT 1 FROM linked v WHERE v.id IN (e.before_version_id,e.after_version_id)
			OR v.schedule_id IN (e.before_schedule_id,e.after_schedule_id))))
), previous_pins AS (
	SELECT v.created_at AS at,'preview:'||v.id AS event_id,jsonb_build_object(
		'id','preview:'||v.id,'at',v.created_at,'kind','preview','job_id',p.job_id,'scenario_id',v.scenario_id,
		'before_version_id',v.parent_id,'after_version_id',v.id,
		'details',jsonb_build_object('preview_job_id',p.job_id,'best_revision',p.best_revision)
	) AS event
	FROM pinned_job_previews p JOIN planning_versions v ON v.id=p.version_id
	WHERE p.job_id=$1 AND NOT EXISTS(SELECT 1 FROM schedule_run_events e
		WHERE e.job_id=p.job_id AND e.kind='preview' AND e.after_version_id=v.id)
), past_layers AS (
	SELECT v.created_at AS at,'layer:'||v.id AS event_id,jsonb_build_object(
		'id','layer:'||v.id,'at',v.created_at,'kind','layer_advanced','job_id',$1,'scenario_id',v.scenario_id,
		'before_version_id',v.parent_id,'after_version_id',v.id,'before_schedule_id',parent.schedule_id,'after_schedule_id',v.schedule_id,
		'details',jsonb_build_object('layer',record.layer,'complete',record.complete)
	) AS event
	FROM linked v JOIN planning_versions record ON record.id=v.id
	LEFT JOIN planning_versions parent ON parent.id=v.parent_id
	WHERE v.kind='layer' AND v.schedule_id=$3 AND NOT EXISTS(
		SELECT 1 FROM schedule_run_events e WHERE e.kind='layer_advanced' AND e.after_version_id=v.id)
), changes AS (
	SELECT a.at,'audit:'||a.id AS event_id,jsonb_build_object(
		'id','audit:'||a.id,'at',a.at,'kind',CASE a.reason
			WHEN 'commit manual schedule draft' THEN 'manual_commit'
			WHEN 'restore saved schedule as a new version' THEN 'restored'
			WHEN 'fork scenario from saved version' THEN 'forked'
			WHEN 'approve complete scenario version' THEN 'approved' END,
		'job_id',$1,'scenario_id',COALESCE(v.scenario_id,linked_source.scenario_id),
		'before_version_id',CASE WHEN a.reason<>'approve complete scenario version' THEN COALESCE(v.parent_id,linked_source.id) END,
		'after_version_id',COALESCE(to_jsonb(v.id),a.after->'root_version_id'),
		'before_schedule_id',COALESCE(to_jsonb(parent.schedule_id),a.diff->'base_schedule_id',
			a.diff->'previous_schedule_id',to_jsonb(linked_source.schedule_id)),
		'after_schedule_id',v.schedule_id,'draft_revision',a.diff->'draft_revision',
		'details',CASE a.reason
			WHEN 'commit manual schedule draft' THEN jsonb_build_object('change_count',a.diff->'change_count','placement_diff',a.diff->'placement_diff','blocking',a.diff->'blocking')
			WHEN 'restore saved schedule as a new version' THEN jsonb_build_object('restored_from_version_id',a.diff->'restored_from_version_id','source_schedule_id',a.diff->'source_schedule_id')
			WHEN 'fork scenario from saved version' THEN jsonb_build_object('new_scenario_id',a.entity_id)
			ELSE NULL END,
		'actor',jsonb_build_object(
			'type',CASE a.actor_type WHEN 'ai_agent' THEN 'agent' WHEN 'solver' THEN 'system' ELSE 'human' END,
			'id',a.actor_id,'display_name',CASE WHEN a.actor_type<>'solver' THEN COALESCE(NULLIF(u.display_name,''),u.login) END)
	) AS event
	FROM audit_log a
	LEFT JOIN planning_versions v ON (a.entity='planning_version' AND a.entity_id=v.id::text)
		OR (a.entity='planning_approval' AND a.entity_id=(v.scenario_id::text||':'||v.id::text))
	LEFT JOIN planning_versions parent ON parent.id=v.parent_id AND a.reason<>'approve complete scenario version'
	LEFT JOIN linked linked_source ON a.entity='planning_scenario' AND a.after->>'branch_parent_version_id'=linked_source.id::text
	LEFT JOIN users u ON u.id::text=a.actor_id AND a.actor_type<>'solver'
	WHERE (a.entity='planning_version' AND a.reason IN ('commit manual schedule draft','restore saved schedule as a new version')
		AND v.scenario_id=$2 AND (EXISTS(SELECT 1 FROM linked l WHERE l.id=v.id OR l.id=v.parent_id
			OR (a.reason='restore saved schedule as a new version' AND a.diff->>'restored_from_version_id'=l.id::text))
			OR ($3>0 AND a.diff->>'base_schedule_id'=$3::text)))
		OR (a.entity='planning_approval' AND a.reason='approve complete scenario version'
			AND EXISTS(SELECT 1 FROM linked l WHERE l.id=v.id))
		OR (a.entity='planning_scenario' AND a.reason='fork scenario from saved version' AND linked_source.id IS NOT NULL)
)
SELECT jsonb_strip_nulls(event) FROM (
	SELECT * FROM explicit_events UNION ALL SELECT * FROM previous_pins UNION ALL
	SELECT * FROM past_layers UNION ALL SELECT * FROM changes
) events
WHERE ($5::timestamptz IS NULL OR (at,event_id)<($5::timestamptz,$6::text))
ORDER BY at DESC,event_id DESC LIMIT $4
`

func readEvents(ctx context.Context, st *store.Store, run Run, before string, limit int) ([]Event, string, error) {
	out := make([]Event, 0)
	var until *time.Time
	var eventID string
	if before != "" {
		raw, err := base64.RawURLEncoding.DecodeString(before)
		stamp, id, ok := strings.Cut(string(raw), "|")
		at, parseErr := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || !ok || parseErr != nil || id == "" || len(id) > 128 {
			return nil, "", ErrCursor
		}
		until, eventID = &at, id
	}
	if limit <= 0 || limit > maxRunEvents {
		limit = maxRunEvents
	}
	rows, err := st.Pool().Query(ctx, timelineQuery, run.ID, run.ScenarioID, run.ScheduleID, limit+1, until, eventID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, "", err
		}
		var event Event
		if err := json.Unmarshal(raw, &event); err != nil {
			return nil, "", err
		}
		out = append(out, event)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = base64.RawURLEncoding.EncodeToString([]byte(last.At.UTC().Format(time.RFC3339Nano) + "|" + last.ID))
	}
	// Preserve chronology and stable ID ordering among equally timestamped rows.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, next, nil
}
