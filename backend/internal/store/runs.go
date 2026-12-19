package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// RunEvent is an explicit user/domain action, not worker polling or a search checkpoint.
type RunEvent struct {
	Kind             string
	JobID            string
	ScenarioID       int64
	BeforeScheduleID int64
	AfterScheduleID  int64
	BeforeVersionID  int64
	AfterVersionID   int64
	DraftRevision    int64
	Details          any
}

func actorParts(actor Actor) (kind, id *string, numericID *int64) {
	if !actor.Type.Valid() || actor.ID == "" {
		return nil, nil, nil
	}
	t := string(actor.Type)
	if parsed, err := strconv.ParseInt(actor.ID, 10, 64); err == nil && parsed > 0 && t != "solver" {
		numericID = &parsed
	}
	return &t, &actor.ID, numericID
}

// RecordRunAccepted is called in the same transaction that queues the job.
func RecordRunAccepted(ctx context.Context, tx pgx.Tx, actor Actor, id string, ownerID, parentScheduleID, baseVersionID int64) error {
	kind, actorID, accountID := actorParts(actor)
	_, err := tx.Exec(ctx, `INSERT INTO schedule_run_initial (job_id,owner_id,initiator_type,initiator_id,initiator_display_name,parent_schedule_id,base_version_id)
		VALUES ($1,NULLIF($2::bigint,0),$3,$4,
			(SELECT COALESCE(NULLIF(display_name,''),login) FROM users WHERE id=$5),
			NULLIF($6::bigint,0),NULLIF($7::bigint,0))`,
		id, ownerID, kind, actorID, accountID, parentScheduleID, baseVersionID)
	return err
}

// RecordRunInputs freezes the dataset and effective weights first handed to
// the worker. Recovery can replay the same job, but must not overwrite those inputs.
func (s *Store) RecordRunInputs(ctx context.Context, id string, datasetVersionID *int64, weights map[string]float64, profileID *int64, profileName string) error {
	if id == "" {
		return nil
	}
	raw, err := json.Marshal(weights)
	if err != nil {
		return err
	}
	tag, err := s.Pool().Exec(ctx, `UPDATE schedule_run_initial SET
		dataset_version_id=$2,effective_weights=$3,weight_profile_id=$4,
		weight_profile_name=NULLIF($5::text,''),initialized_at=clock_timestamp()
		WHERE job_id=$1 AND initialized_at IS NULL`, id, datasetVersionID, raw, profileID, profileName)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	var same *bool
	err = s.Pool().QueryRow(ctx, `SELECT dataset_version_id IS NOT DISTINCT FROM $2::bigint
		AND effective_weights=$3::jsonb AS same FROM schedule_run_initial WHERE job_id=$1`,
		id, datasetVersionID, raw).Scan(&same)
	if errors.Is(err, pgx.ErrNoRows) {
		// Old jobs have no immutable initial metadata and may be recovered by
		// the same worker. Never create a misleading inferred record for them.
		return nil
	}
	if err != nil {
		return err
	}
	if same == nil || !*same {
		return ErrDatasetChanged
	}
	return nil
}

// AppendRunEvent records only a successful explicit action. Callers must use
// their mutation transaction so a rolled-back operation cannot appear in Runs.
func AppendRunEvent(ctx context.Context, tx pgx.Tx, actor Actor, event RunEvent) error {
	kind, actorID, accountID := actorParts(actor)
	payload, err := jsonOrNil(event.Details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO schedule_run_events
		(kind,job_id,scenario_id,actor_type,actor_id,actor_display_name,before_schedule_id,after_schedule_id,
		 before_version_id,after_version_id,draft_revision,details)
		VALUES ($1,NULLIF($2::text,''),NULLIF($3::bigint,0),$4,$5,
			(SELECT COALESCE(NULLIF(display_name,''),login) FROM users WHERE id=$6),
			NULLIF($7::bigint,0),NULLIF($8::bigint,0),NULLIF($9::bigint,0),NULLIF($10::bigint,0),
			NULLIF($11::bigint,0),$12)`,
		event.Kind, event.JobID, event.ScenarioID, kind, actorID, accountID, event.BeforeScheduleID,
		event.AfterScheduleID, event.BeforeVersionID, event.AfterVersionID, event.DraftRevision, payload)
	return err
}
