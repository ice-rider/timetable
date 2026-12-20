package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDemoKeepsExactOutcomeAndReinvestsTheCap(t *testing.T) {
	runDemo := func(flags ...string) report {
		t.Helper()
		var b bytes.Buffer
		if err := run(t.Context(), bytes.NewReader(nil), &b, append([]string{"-demo"}, flags...)); err != nil {
			t.Fatal(err)
		}
		var out report
		if err := json.Unmarshal(b.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	old := runDemo("-exact-budget", "2")
	gated := runDemo("-exact-budget", "2", "-early-day-limit")
	if old.Early || old.Chosen != 2 || old.NativeChecks != 2 || old.NativeDailyRejects != 1 ||
		gated.Chosen != old.Chosen || gated.FinalMissingHours != old.FinalMissingHours || gated.FinalSoftPenalty != old.FinalSoftPenalty ||
		gated.NativeChecks != 1 || gated.EarlyDailyRejects != 1 {
		t.Fatalf("same-order mismatch: old %+v; gate %+v", old, gated)
	}
	shortOld := runDemo("-exact-budget", "1")
	shortGate := runDemo("-exact-budget", "1", "-early-day-limit")
	if shortOld.Chosen != 0 || shortGate.Chosen != 2 || shortGate.FinalMissingHours != 0 {
		t.Fatalf("wrong fixed cap behavior: old %+v; gate %+v", shortOld, shortGate)
	}
}

func TestPinnedMoveRejectedBeforeEvaluation(t *testing.T) {
	q := demoRequest()
	x := q.Draft[2]
	x.Slot.Period = 5
	q.Candidates = [][]placement{{x}}
	for _, early := range []bool{false, true} {
		r, err := evaluate(t.Context(), q, early, 1)
		if err != nil || r.OtherRejects != 1 || r.NativeChecks != 0 || r.Chosen != 0 {
			t.Fatalf("changed pinned assignment: %+v; %v", r, err)
		}
	}
}
