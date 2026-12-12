package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrArchived = errors.New("archived schedule is read-only")
var ErrDatasetChanged = errors.New("active dataset changed during generation")

type inputSnapshot struct {
	Input    engine.Input
	Periods  []db.Period
	Metadata json.RawMessage
}

func currentSnapshot(ctx context.Context, q *db.Queries) (inputSnapshot, error) {
	in, err := (&Store{Queries: q}).loadInput(ctx)
	if err != nil {
		return inputSnapshot{}, err
	}
	periods, err := q.ListPeriods(ctx)
	return inputSnapshot{Input: in, Periods: periods}, err
}

func snapshotForStorage(ctx context.Context, q *db.Queries) (inputSnapshot, error) {
	snap, err := currentSnapshot(ctx, q)
	if err != nil {
		return inputSnapshot{}, err
	}
	snap.Metadata, err = q.ProjectionMetadata(ctx)
	return snap, err
}

func readSnapshot(ctx context.Context, q *db.Queries, id int64) (inputSnapshot, error) {
	data, err := q.GetDatasetSnapshot(ctx, id)
	if err != nil {
		return inputSnapshot{}, err
	}
	var snap inputSnapshot
	err = json.Unmarshal(data, &snap)
	return snap, err
}

// LoadActiveProblem holds a shared lock while resolving all local identifiers.
// Callers persisting a result later must compare the returned version at commit.
func (s *Store) LoadActiveProblem(ctx context.Context) (*engine.Problem, pgtype.Int8, error) {
	var input engine.Input
	var version pgtype.Int8
	err := s.InTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var e error
		version, e = q.ShareActiveDataset(ctx)
		if e != nil {
			return e
		}
		input, e = (&Store{Queries: q}).loadInput(ctx)
		return e
	})
	if err != nil {
		return nil, version, err
	}
	p, err := engine.NewProblem(input)
	return p, version, err
}

// LoadProblemVersion resolves the original local IDs even after a later import.
func (s *Store) LoadProblemVersion(ctx context.Context, id int64) (*engine.Problem, error) {
	snap, err := readSnapshot(ctx, s.Queries, id)
	if err != nil {
		return nil, err
	}
	return engine.NewProblem(snap.Input)
}

func saveSnapshot(ctx context.Context, q *db.Queries, id int64, snap inputSnapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return q.PutDatasetSnapshot(ctx, db.PutDatasetSnapshotParams{DatasetVersionID: id, Snapshot: data})
}

func SnapshotActiveInput(ctx context.Context, q *db.Queries, id int64) error {
	snap, err := snapshotForStorage(ctx, q)
	if err != nil {
		return err
	}
	if _, err = engine.NewProblem(snap.Input); err != nil {
		return err
	}
	return saveSnapshot(ctx, q, id, snap)
}

// ArchiveWorkingSet runs under the exclusive active_dataset lock, before any
// reference row is cleared. Preserve pre-versioning schedules and local edits.
func ArchiveWorkingSet(ctx context.Context, q *db.Queries, active pgtype.Int8) error {
	ids, err := q.LockCurrentSchedules(ctx)
	if err != nil {
		return err
	}
	snap, err := snapshotForStorage(ctx, q)
	if errors.Is(err, ErrNoTimeGrid) && len(ids) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	period := "Не указан"
	if active.Valid {
		old, err := readSnapshot(ctx, q, active.Int64)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(old, snap) {
			period, err = q.GetVersionPeriod(ctx, active.Int64)
			if err != nil {
				return err
			}
			active.Valid = false
		}
	}
	if !active.Valid {

		if err := q.EnsureAcademicPeriod(ctx, period); err != nil {
			return err
		}
		id, err := q.CreateDatasetVersion(ctx, period)
		if err != nil {
			return err
		}
		if err = saveSnapshot(ctx, q, id, snap); err != nil {
			return err
		}
		active = pgtype.Int8{Int64: id, Valid: true}
	}
	if len(ids) == 0 {
		return nil
	}
	p, err := engine.NewProblem(snap.Input)
	if err != nil {
		return err
	}
	for _, id := range ids {
		sch, err := LoadSchedule(ctx, q, p, id)
		if err != nil {
			return fmt.Errorf("archive schedule %d: %w", id, err)
		}
		data, err := json.Marshal(sch.Assignments())
		if err != nil {
			return err
		}
		if err = q.PutArchivedAssignments(ctx, db.PutArchivedAssignmentsParams{ScheduleID: id, Placements: data}); err != nil {
			return err
		}
		if err = q.ArchiveSchedule(ctx, db.ArchiveScheduleParams{ID: id, DatasetVersionID: active}); err != nil {
			return err
		}
	}
	return nil
}

// ReadSchedule takes a consistent read across the active/archive boundary.
func (s *Store) ReadSchedule(ctx context.Context, id int64) (row db.Schedule, sch *engine.Schedule, periods []db.Period, err error) {
	err = s.InTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.ShareActiveDataset(ctx); err != nil {
			return err
		}
		var e error
		row, e = q.GetSchedule(ctx, id)
		if e != nil {
			return e
		}
		var snap inputSnapshot
		if row.Archived {
			snap, e = readSnapshot(ctx, q, row.DatasetVersionID.Int64)
		} else {
			snap, e = currentSnapshot(ctx, q)
		}
		if e != nil {
			return e
		}
		p, e := engine.NewProblem(snap.Input)
		if e != nil {
			return e
		}
		periods = snap.Periods
		sch, e = LoadSchedule(ctx, q, p, id)
		return e
	})
	return
}
