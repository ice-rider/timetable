package store

import (
	"context"
	"fmt"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5/pgtype"
)

// ReadScheduleSnapshot reads only visible schedules through queries already
// bound to a transaction with a stable projection. A read-only caller uses
// REPEATABLE READ; a writer holds its active-dataset lock. Unlike ReadSchedule,
// this helper does not acquire locks itself.
func ReadScheduleSnapshot(ctx context.Context, q *db.Queries, active pgtype.Int8, id int64) (db.Schedule, *engine.Schedule, []db.Period, error) {
	row, err := q.GetSchedule(ctx, id)
	if err != nil {
		return row, nil, nil, err
	}
	if !row.DatasetVersionID.Valid {
		return row, nil, nil, fmt.Errorf("schedule is not bound to a dataset")
	}
	var snap inputSnapshot
	switch {
	case row.Archived:
		snap, err = readSnapshot(ctx, q, row.DatasetVersionID.Int64)
	case !active.Valid || active.Int64 != row.DatasetVersionID.Int64:
		return row, nil, nil, ErrDatasetChanged
	default:
		snap, err = currentSnapshot(ctx, q)
	}
	if err != nil {
		return row, nil, nil, err
	}
	p, err := engine.NewProblem(snap.Input)
	if err != nil {
		return row, nil, nil, err
	}
	schedule, err := LoadSchedule(ctx, q, p, id)
	return row, schedule, snap.Periods, err
}
