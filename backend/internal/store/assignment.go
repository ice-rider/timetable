package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// WriteAssignment upserts a legacy placement when no teaching weeks are set; otherwise it stores the week mask and duration.
func WriteAssignment(ctx context.Context, q *db.Queries, row db.UpsertAssignmentParams, a engine.Assignment) error {
	if a.Weeks == 0 {
		return q.UpsertAssignment(ctx, row)
	}
	return q.InsertTeachingAssignment(ctx, db.InsertTeachingAssignmentParams{
		ScheduleID: row.ScheduleID, LessonID: row.LessonID, Day: row.Day, Period: row.Period,
		Parity: row.Parity, RoomID: row.RoomID, Pinned: row.Pinned,
		Weeks: int64(a.Weeks), Duration: int16(a.Length()),
		AlternatingWith: pgtype.Int8{Int64: int64(a.AlternatingWith), Valid: a.AlternatingWith != 0},
	})
}
