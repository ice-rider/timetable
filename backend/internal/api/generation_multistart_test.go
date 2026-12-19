package api

import (
	"context"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

func testActor() store.Actor { return store.Actor{Type: db.ActorTypeHuman, ID: "test-admin"} }

func seedDemo(t *testing.T, st *store.Store) {
	t.Helper()
	if _, err := seed.Load(t.Context(), st, seed.Build()); err != nil {
		t.Fatal(err)
	}
}

func waitTerminal(t *testing.T, m *jobManager, id string) jobView {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		v, ok := m.get(id)
		if ok && (v.Status == "completed" || v.Status == "failed" || v.Status == "cancelled") {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not reach terminal state", id)
	return jobView{}
}

// One saved schedule per job, queue runs one job at a time, job-pool = 1.
func TestJobPoolOneAndSingleSchedulePerJob(t *testing.T) {
	t.Setenv("SOLVER_MAX_ACTIVE_JOBS", "")
	st := storetest.New(t)
	seedDemo(t, st)
	m := newJobManager(st)
	if cap(m.workers) != 1 {
		t.Fatalf("job pool = %d, want 1", cap(m.workers))
	}
	a := testActor()
	j1, err := m.start(a, generateInput{Name: "a", BudgetSeconds: 1, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	j2, err := m.start(a, generateInput{Name: "b", BudgetSeconds: 1, Seed: 2})
	if err != nil {
		t.Fatal(err)
	}
	v1 := waitTerminal(t, m, j1.ID)
	v2 := waitTerminal(t, m, j2.ID)
	for _, v := range []jobView{v1, v2} {
		if v.Status != "completed" {
			t.Fatalf("job status=%s err=%s", v.Status, v.Error)
		}
		if v.ScheduleID <= 0 {
			t.Fatalf("no schedule saved for %s", v.ID)
		}
	}
	if v1.ScheduleID == v2.ScheduleID {
		t.Fatalf("two jobs share schedule %d", v1.ScheduleID)
	}
}

// /stop cancels the whole job; it finishes and saves best-so-far.
func TestStopCancelsAndSavesBest(t *testing.T) {
	st := storetest.New(t)
	seedDemo(t, st)
	m := newJobManager(st)
	j, err := m.start(testActor(), generateInput{Name: "stopme", BudgetSeconds: 60, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		view, _ := m.get(j.ID)
		if view.Preview != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not produce a preview: status=%s error=%s", view.Status, view.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !m.stop(j.ID) {
		t.Fatal("stop returned false")
	}
	v := waitTerminal(t, m, j.ID)
	if v.Status != "cancelled" {
		t.Fatalf("status=%s, want cancelled", v.Status)
	}
	row, err := st.GetScheduleJob(t.Context(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.ScheduleID <= 0 || !row.ScheduleID.Valid || row.ScheduleID.Int64 != v.ScheduleID {
		t.Fatalf("cancelled job did not link the saved schedule: view=%d stored=%v", v.ScheduleID, row.ScheduleID)
	}
}

// /continue launches N solvers from the checkpoint and saves exactly one schedule.
func TestContinueSavesOneSchedule(t *testing.T) {
	st := storetest.New(t)
	seedDemo(t, st)
	m := newJobManager(st)
	a := testActor()
	src, err := m.start(a, generateInput{Name: "src", BudgetSeconds: 1, Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	sv := waitTerminal(t, m, src.ID)
	if sv.Status != "completed" {
		t.Fatalf("source status=%s err=%s", sv.Status, sv.Error)
	}
	cont, err := m.continueJob(context.Background(), a, src.ID, continueInput{BudgetSeconds: 1, StopWhenZero: true})
	if err != nil {
		t.Fatal(err)
	}
	cv := waitTerminal(t, m, cont.ID)
	if cv.Status != "completed" {
		t.Fatalf("continue status=%s err=%s", cv.Status, cv.Error)
	}
	if cv.ContinuationOf != src.ID {
		t.Fatalf("continuation_of=%q want %q", cv.ContinuationOf, src.ID)
	}
	if cv.Attempt != 2 {
		t.Fatalf("attempt=%d want 2", cv.Attempt)
	}
	if cv.ScheduleID <= 0 {
		t.Fatal("continue did not save a schedule")
	}
	// not worse than source on hard violations
	if sv.Result != nil && cv.Result != nil && cv.Result.HardViolations > sv.Result.HardViolations {
		t.Fatalf("continue worsened hard: %d > %d", cv.Result.HardViolations, sv.Result.HardViolations)
	}
	// one extra schedule persisted (source + continue), not N
	var n int
	if err := st.Pool().QueryRow(context.Background(), "SELECT count(*) FROM schedules").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("schedules=%d, want 2 (one per job)", n)
	}
}
