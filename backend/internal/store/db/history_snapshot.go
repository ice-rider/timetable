package db

import "context"

// GetScheduleHistoryPreferences reads the frozen historical scoring input.
// A missing row is expected for schedules saved before this feature.
func (q *Queries) GetScheduleHistoryPreferences(ctx context.Context, id int64) ([]byte, error) {
	var raw []byte
	err := q.db.QueryRow(ctx, `SELECT snapshot FROM schedule_history_preferences WHERE schedule_id=$1`, id).Scan(&raw)
	return raw, err
}
