package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// Store gives access to the database: generated queries plus transactions.
type Store struct {
	*db.Queries
	pool *pgxpool.Pool
}

// HistoricalObservation is a persisted historical row with an explicitly
// confirmed link to an activity in the active dataset.
type HistoricalObservation struct {
	ActivityID string
	Day        string
	Period     int
	Room       string
}

// Open connects to PostgreSQL and verifies the connection.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return New(pool), nil
}

// New wraps an existing pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{Queries: db.New(pool), pool: pool}
}

// Pool returns the underlying connection pool.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Close releases all connections.
func (s *Store) Close() { s.pool.Close() }

// ConfirmedHistoricalActivity returns a mapping only when it was explicitly
// confirmed against the currently active dataset version.
func (s *Store) ConfirmedHistoricalActivity(ctx context.Context, sourceID int64, historicalID string) (string, bool, error) {
	var activity string
	err := s.pool.QueryRow(ctx, `SELECT m.activity_id FROM historical_matches m JOIN active_dataset a ON a.singleton AND a.dataset_version_id=m.dataset_version_id WHERE m.source_id=$1 AND m.historical_id=$2 AND m.state='confirmed' AND m.activity_id IS NOT NULL`, sourceID, historicalID).Scan(&activity)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return activity, true, nil
}

// ListConfirmedHistoricalObservations returns only manually confirmed matches
// for the active dataset version. Proposals and stale dataset links are ignored.
func (s *Store) ListConfirmedHistoricalObservations(ctx context.Context) ([]HistoricalObservation, error) {
	rows, err := s.pool.Query(ctx, `SELECT m.activity_id, COALESCE(m.historical->>'day',''),
		COALESCE((m.historical->>'period')::integer,0), COALESCE(m.historical->>'room','')
		FROM historical_matches m JOIN active_dataset a ON a.singleton
		AND a.dataset_version_id=m.dataset_version_id
		WHERE m.state='confirmed' AND m.activity_id IS NOT NULL
		ORDER BY m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	observations := make([]HistoricalObservation, 0)
	for rows.Next() {
		var observation HistoricalObservation
		if err := rows.Scan(&observation.ActivityID, &observation.Day, &observation.Period, &observation.Room); err != nil {
			return nil, err
		}
		observations = append(observations, observation)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return observations, nil
}

// Migrate applies pending migrations.
func (s *Store) Migrate(ctx context.Context) error { return Migrate(ctx, s.pool) }

// InTx runs fn in a transaction. The transaction commits if fn returns nil and
// rolls back otherwise.
func (s *Store) InTx(ctx context.Context, fn func(q *db.Queries, tx pgx.Tx) error) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
			}
		}
	}()
	if err = fn(s.WithTx(tx), tx); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
