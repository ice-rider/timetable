package api

import (
	"context"
	"errors"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// The transaction owns only the advisory lock. Checkpoints commit independently
// and releasing the connection after a crash makes the job claimable again.
func (m *jobManager) ownSearch(ctx context.Context, id string) (pgx.Tx, error) {
	tx, err := m.st.Pool().Begin(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := m.st.WithTx(tx).TryOwnSearch(ctx, id)
	if err != nil || !ok {
		_ = tx.Rollback(context.Background())
		return nil, err
	}
	return tx, nil
}

func (m *jobManager) recoverSearches(ctx context.Context) error {
	ids, err := m.st.RecoverableSearches(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		tx, err := m.ownSearch(ctx, id)
		if err != nil {
			return err
		}
		if tx == nil {
			continue
		}
		if err := m.restoreJob(ctx, tx, id); err != nil {
			_ = tx.Rollback(context.Background())
			return err
		}
	}
	return nil
}

func (m *jobManager) restoreJob(ctx context.Context, tx pgx.Tx, id string) error {
	row, err := m.st.WithTx(tx).GetScheduleJob(ctx, id)
	if err != nil {
		return err
	}
	if row.Status == "queued" && row.ScenarioID.Valid && !row.ScheduleID.Valid {
		// The previous process died after atomically queuing the job and claiming
		// the layer, but before it could start the worker. A live queue holder owns
		// the advisory lock, so reaching this branch proves the claim is orphaned.
		err := m.st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE schedule_jobs SET status='failed',error='worker process stopped before queued job started',finished_at=now(),updated_at=now() WHERE id=$1 AND status='queued'`, id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE planning_layer_state SET active_job_id=NULL,updated_at=now() WHERE scenario_id=$1 AND active_job_id=$2`, row.ScenarioID.Int64, id)
			return err
		})
		_ = tx.Rollback(context.Background())
		return err
	}
	if row.Status != "running" || row.ScheduleID.Valid {
		return tx.Rollback(ctx)
	}
	job := jobFromDBRow(row)
	var initialWeights []byte
	if err := tx.QueryRow(ctx, `SELECT effective_weights FROM schedule_run_initial WHERE job_id=$1`, id).Scan(&initialWeights); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if len(initialWeights) > 0 {
		job.weightsSnapshot = mapFromJSON(initialWeights)
	}
	if job.scenarioID > 0 {
		var vuc, parent pgtype.Int8
		if err := m.st.Pool().QueryRow(ctx, `SELECT vuc_version_id,parent_schedule_id FROM planning_layer_state WHERE scenario_id=$1 AND active_job_id=$2 AND current_layer=$3`, job.scenarioID, id, string(job.layer)).Scan(&vuc, &parent); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				if failErr := m.failUnrestorableLayerJob(ctx, job); failErr != nil {
					return failErr
				}
				_ = tx.Rollback(context.Background())
				return nil
			}
			return err
		}
		if vuc.Valid {
			job.vucVersionID = vuc.Int64
		}
		if parent.Valid {
			job.parentScheduleID = parent.Int64
		}
	}
	saved, err := m.service.ReadSearch(ctx, id)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		job.status = "failed"
		job.err = "cannot restore search checkpoint; start a new branch"
		now := time.Now()
		job.finishedAt = &now
		if job.scenarioID > 0 {
			if err := m.st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `UPDATE schedule_jobs SET status='failed',error=$2,finished_at=now(),updated_at=now() WHERE id=$1 AND status='running'`, id, job.err); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE planning_layer_state SET active_job_id=NULL,updated_at=now() WHERE scenario_id=$1 AND active_job_id=$2`, job.scenarioID, id)
				return err
			}); err != nil {
				return err
			}
		} else {
			m.persistJob(ctx, job)
		}
		return tx.Rollback(ctx)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	job.cancel = cancel
	job.owner = tx
	job.restore = saved
	in := generateInput{
		Name: job.name, TimeMode: timeMode(job.budgetSeconds), BudgetSeconds: job.budgetSeconds,
		Seed: job.seed, WeightProfileID: job.weightProfileID, StopWhenZero: job.stopWhenZero,
		ContinuationOf: job.continuationOf, ContinueFromScheduleID: job.continueFromScheduleID,
		Attempt: job.attempt, TotalBudgetSeconds: job.totalBudgetSeconds,
	}
	m.mu.Lock()
	m.jobs[id] = job
	m.mu.Unlock()
	go m.run(runCtx, saved.Actor, in, job)
	return nil
}

func (m *jobManager) failUnrestorableLayerJob(ctx context.Context, job *generationJob) error {
	const message = "cannot restore search checkpoint; scenario layer claim is missing or changed, start a new branch"
	return m.st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		failed, err := tx.Exec(ctx, `UPDATE schedule_jobs SET status='failed',error=$2,finished_at=now(),updated_at=now() WHERE id=$1 AND status='running' AND schedule_id IS NULL`, job.id, message)
		if err != nil {
			return err
		}
		if failed.RowsAffected() != 1 {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE planning_layer_state SET active_job_id=NULL,updated_at=now() WHERE scenario_id=$1 AND active_job_id=$2`, job.scenarioID, job.id)
		return err
	})
}
