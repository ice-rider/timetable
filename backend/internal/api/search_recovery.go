package api

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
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
	if row.Status != "running" || row.ScheduleID.Valid {
		return tx.Rollback(ctx)
	}
	job := jobFromDBRow(row)
	saved, err := m.service.ReadSearch(ctx, id)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		job.status = "failed"
		job.err = "cannot restore search checkpoint; start a new branch"
		now := time.Now()
		job.finishedAt = &now
		m.persistJob(ctx, job)
		return tx.Rollback(ctx)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	job.cancel = cancel
	job.owner = tx
	job.restore = saved
	in := generateInput{Name: job.name, TimeMode: timeMode(job.budgetSeconds), BudgetSeconds: job.budgetSeconds, Seed: job.seed, WeightProfileID: job.weightProfileID, StopWhenZero: job.stopWhenZero}
	m.mu.Lock()
	m.jobs[id] = job
	m.mu.Unlock()
	go m.run(runCtx, saved.Actor, in, job)
	return nil
}
