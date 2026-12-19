package store_test

import (
	"reflect"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
	"github.com/jackc/pgx/v5"
)

func TestHistoricalPreferenceSnapshotIsInheritedAndFrozen(t *testing.T) {
	st := storetest.New(t)
	ctx := t.Context()
	if _, err := seed.Load(ctx, st, seed.Build()); err != nil {
		t.Fatal(err)
	}
	first, err := st.CreateSchedule(ctx, "snapshot source")
	if err != nil {
		t.Fatal(err)
	}
	next, err := st.CreateSchedule(ctx, "snapshot copy")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := st.CreateSchedule(ctx, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	history := preferences.Aggregate([]preferences.Observation{{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "101"}})
	if err := st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		if err := store.SaveScheduleHistoryPreferences(ctx, tx, first.ID, history); err != nil {
			return err
		}
		return store.CopyScheduleHistoryPreferences(ctx, tx, first.ID, next.ID)
	}); err != nil {
		t.Fatal(err)
	}
	problem, err := st.LoadProblem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{first.ID, next.ID, legacy.ID} {
		schedule, err := st.LoadSchedule(ctx, problem, id)
		if err != nil {
			t.Fatal(err)
		}
		var want preferences.Set
		if id != legacy.ID {
			want = history
		}
		if !reflect.DeepEqual(schedule.HistoricalPreferences, want) || !reflect.DeepEqual(schedule.Clone().HistoricalPreferences, want) {
			t.Fatalf("wrong snapshot for schedule %d", id)
		}
	}
	if _, err := st.Pool().Exec(ctx, `UPDATE schedule_history_preferences SET snapshot='{}' WHERE schedule_id=$1`, next.ID); err == nil {
		t.Fatal("the inherited scoring snapshot was mutable")
	}
}
