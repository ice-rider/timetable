package api

import (
	"sync"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

func TestGenerationTime(t *testing.T) {
	long, zero := 3600, 0
	for _, tc := range []struct {
		mode         string
		duration     *int
		legacy, want int
	}{
		{"", nil, 0, 30}, {"", nil, 301, 301}, {"duration", &long, 0, 3600}, {"until_stopped", nil, 0, 0},
		{"duration", nil, 0, -1}, {"duration", &zero, 0, -1}, {"duration", &long, 2, -1},
		{"until_stopped", &long, 0, -1}, {"until_stopped", nil, 2, -1}, {"bad", nil, 0, -1}, {"", &long, 0, -1},
	} {
		a := generateInput{TimeMode: tc.mode, DurationSeconds: tc.duration, BudgetSeconds: tc.legacy, StopWhenZero: true}
		b := continueInput{TimeMode: tc.mode, DurationSeconds: tc.duration, BudgetSeconds: tc.legacy, StopWhenZero: true}
		for _, err := range []error{a.validate(), b.validate()} {
			if (err != nil) != (tc.want < 0) {
				t.Errorf("%+v: %v", tc, err)
			}
		}
		if tc.want >= 0 && (a.BudgetSeconds != tc.want || b.BudgetSeconds != tc.want || tc.want == 0 && (a.StopWhenZero || b.StopWhenZero)) {
			t.Errorf("invalid time settings %+v", tc)
		}
	}
}

func TestUntilStoppedQueue(t *testing.T) {
	st := storetest.New(t)
	seedDemo(t, st)
	m := newJobManager(st)
	start := func() jobView {
		j, err := m.start(testActor(), generateInput{TimeMode: "until_stopped", Seed: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.stop(j.ID); waitTerminal(t, m, j.ID) })
		return j
	}
	j := start()
	deadline := time.Now().Add(15 * time.Second)
	for {
		v, _ := m.get(j.ID)
		if v.Preview != nil {
			break
		}
		if time.Now().After(deadline) || v.Status == "failed" {
			t.Fatalf("no preview %s %s", v.Status, v.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	q := start()
	m.stop(q.ID)
	if v := waitTerminal(t, m, q.ID); v.Status != "cancelled" || v.ScheduleID != 0 {
		t.Fatal("queued job was executed")
	}
	if v, _ := m.get(j.ID); v.Status != "running" || v.TimeMode != "until_stopped" {
		t.Fatal("job ended before stop")
	}
	type stopResult struct {
		stopped bool
		err     error
	}
	stops := make(chan stopResult, 2)
	var stopWG sync.WaitGroup
	for range 2 {
		stopWG.Add(1)
		go func() {
			defer stopWG.Done()
			stopped, err := m.requestStop(t.Context(), j.ID)
			stops <- stopResult{stopped: stopped, err: err}
		}()
	}
	stopWG.Wait()
	close(stops)
	for result := range stops {
		if result.err != nil || !result.stopped {
			t.Fatalf("concurrent stop was not idempotently accepted: %+v", result)
		}
	}
	v := waitTerminal(t, m, j.ID)
	rows, err := st.ListSchedules(t.Context())
	if err != nil || len(rows) != 1 || rows[0].ID != v.ScheduleID || v.Status != "cancelled" {
		t.Fatalf("saved %d schedules, status %s, error %v", len(rows), v.Status, err)
	}
}
