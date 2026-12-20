package api

import (
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

// Opt in because this exercises the real one-minute checkpoint interval.
func TestSearchProcessCrash(t *testing.T) {
	if os.Getenv("TIMETABLE_CRASH_TEST") != "1" {
		t.Skip("set TIMETABLE_CRASH_TEST=1 for process recovery")
	}
	ctx := t.Context()
	if name := os.Getenv("TIMETABLE_CRASH_CHILD_DB"); name != "" {
		u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		u.Path = "/" + name
		st, err := store.Open(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		m := newJobManager(st)
		j, err := m.start(testActor(), generateInput{Name: "crash test", TimeMode: "until_stopped", Seed: 17})
		if err != nil {
			t.Fatal(err)
		}
		defer m.stop(j.ID)
		time.Sleep(100 * time.Second)
		t.Fatal("parent did not terminate worker")
	}
	t.Setenv("SOLVER_PARALLELISM", "2")
	st := storetest.New(t)
	seedDemo(t, st)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSearchProcessCrash$")
	cmd.Env = append(os.Environ(), "TIMETABLE_CRASH_CHILD_DB="+st.Pool().Config().ConnConfig.Database)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	var id string
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); {
		ids, err := st.RecoverableSearches(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) == 1 {
			row, err := st.ReadSearchCheckpoints(ctx, ids[0])
			if err != nil {
				t.Fatal(err)
			}
			if len(row.Previous) > 0 {
				id = ids[0]
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("checkpoint did not rotate")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected abrupt exit")
	}
	m := newJobManager(st)
	saved, err := m.service.ReadSearch(ctx, id)
	if err != nil || saved.Elapsed < time.Minute {
		t.Fatalf("invalid checkpoint: %v", err)
	}
	if err := m.recoverSearches(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { m.stop(id); waitTerminal(t, m, id) }()
	for deadline := time.Now().Add(10 * time.Second); ; {
		v, ok := m.get(id)
		if !ok || v.Status == "failed" || time.Now().After(deadline) {
			t.Fatalf("restart: %s %s", v.Status, v.Error)
		}
		elapsed, _ := time.ParseDuration(v.Elapsed)
		if v.Status == "running" && elapsed >= saved.Elapsed && v.Preview != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.stop(id)
	v := waitTerminal(t, m, id)
	rows, err := st.ListSchedules(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != v.ScheduleID || v.Placed == 0 {
		t.Fatalf("saved %d schedules after crash: %v", len(rows), err)
	}
}
