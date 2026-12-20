package store

import (
	"context"
	"encoding/json"

	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
	"github.com/jackc/pgx/v5"
)

// SaveScheduleHistoryPreferences freezes the history actually used by the solver.
func SaveScheduleHistoryPreferences(ctx context.Context, tx pgx.Tx, id int64, history preferences.Set) error {
	if len(history) == 0 {
		return nil
	}
	raw, err := json.Marshal(history)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO schedule_history_preferences(schedule_id,snapshot) VALUES($1,$2)`, id, raw)
	return err
}

// CopyScheduleHistoryPreferences inherits the immutable input of a source schedule.
func CopyScheduleHistoryPreferences(ctx context.Context, tx pgx.Tx, from, to int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO schedule_history_preferences(schedule_id,snapshot)
		SELECT $2,snapshot FROM schedule_history_preferences WHERE schedule_id=$1
		ON CONFLICT (schedule_id) DO NOTHING`, from, to)
	return err
}
