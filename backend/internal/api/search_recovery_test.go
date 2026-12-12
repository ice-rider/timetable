package api

import (
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

// Recreate the durable state visible after a crash in a fresh synthetic job.
// No production process is killed or disconnected.
func TestSearchRecovery(t *testing.T) {
	t.Setenv("SOLVER_PARALLELISM", "2")
	st := storetest.New(t)
	seedDemo(t, st)
	ctx := t.Context()
	m := newJobManager(st)
	j, err := m.start(testActor(), generateInput{Name: "source", TimeMode: "until_stopped", Seed: 17})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.stop(j.ID); waitTerminal(t, m, j.ID) }()
	var raw []byte
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		row, err := st.ReadSearchCheckpoints(ctx, j.ID)
		if err == nil {
			raw = row.Latest
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(raw) == 0 {
		t.Fatal("no initial checkpoint")
	}
	other := newJobManager(st)
	if err := other.recoverSearches(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := other.get(j.ID); ok {
		t.Fatal("second owner")
	}
	m.stop(j.ID)
	waitTerminal(t, m, j.ID)
	const id = "00112233445566778899aabbccddeeff"
	m.persistJob(ctx, &generationJob{id: id, status: "running", name: "recovery", seed: 17})
	for _, payload := range [][]byte{[]byte("old"), raw, []byte("corrupt")} {
		if err := st.RotateSearchCheckpoint(ctx, db.RotateSearchCheckpointParams{JobID: id, Latest: payload}); err != nil {
			t.Fatal(err)
		}
	}
	state, err := other.service.ReadSearch(ctx, id)
	if err != nil || len(state.Workers) != 2 {
		t.Fatalf("fallback: %v", err)
	}
	if err := other.recoverSearches(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { other.stop(id); waitTerminal(t, other, id) }()
	for deadline := time.Now().Add(10 * time.Second); ; {
		v, ok := other.get(id)
		if !ok || v.Status == "failed" || time.Now().After(deadline) {
			t.Fatalf("restore: %s %s", v.Status, v.Error)
		}
		if v.Preview != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	other.stop(id)
	v := waitTerminal(t, other, id)
	if v.ScheduleID <= 0 || v.Placed == 0 {
		t.Fatalf("lost best after recovery %s %s", v.Status, v.Error)
	}
}
