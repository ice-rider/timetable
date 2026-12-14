package generation

import (
	"context"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
)

func TestHistoricalPreferenceCannotSelectUnavailableSlot(t *testing.T) {
	p := testProblem(t)
	if len(p.Teachers[0].Avail) == 0 {
		p.Teachers[0].Avail = make([]engine.Availability, p.Grid.CellCount())
	}
	for _, cell := range p.Grid.Cells(domain.Slot{Day: domain.Monday, Period: 2}) {
		p.Teachers[0].Avail[cell] = engine.Unavailable
	}
	history := preferences.Aggregate([]preferences.Observation{
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "R-101"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "R-101"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "R-101"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "R-101"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "R-101"},
	})
	weights := soft.Weights{}
	weights[soft.HistoricalPreferences] = 100_000
	result, err := Solve(context.Background(), p, Options{
		Budget: time.Second, Seed: 91, MaxSteps: 200, Parallelism: 1,
		Weights: &weights, HistoricalPreferences: history,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if violations := hard.Check(result.Schedule, nil); len(violations) != 0 {
		t.Fatalf("historical preference weakened hard constraints: %+v", violations)
	}
	for lesson, assignment := range result.Schedule.Assignments() {
		if assignment.Placed && assignment.Slot.Day == domain.Monday && assignment.Slot.Period == 2 {
			t.Fatalf("lesson %d selected teacher-unavailable historical slot", lesson)
		}
	}
}

func TestEmptyHistoryAndZeroWeightMatchBaselineWithoutPins(t *testing.T) {
	p := testProblem(t)
	weights := soft.DefaultWeights()
	weights[soft.HistoricalPreferences] = 0
	base := Options{Budget: time.Minute, Seed: 918, MaxSteps: 200, Parallelism: 1, Weights: &weights}
	baseline, err := Solve(context.Background(), p, base, nil)
	if err != nil {
		t.Fatal(err)
	}
	empty := base
	empty.HistoricalPreferences = preferences.Set{}
	emptyResult, err := Solve(context.Background(), p, empty, nil)
	if err != nil {
		t.Fatal(err)
	}
	history := preferences.Aggregate([]preferences.Observation{{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "R-101"}})
	zeroWeight := base
	zeroWeight.HistoricalPreferences = history
	zeroWeightResult, err := Solve(context.Background(), p, zeroWeight, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, result := range map[string]*Solved{"empty history": emptyResult, "zero weight": zeroWeightResult} {
		if !assignmentsEqual(baseline.Schedule.Assignments(), result.Schedule.Assignments()) {
			t.Errorf("%s changed baseline assignments", name)
		}
		for i, assignment := range result.Schedule.Assignments() {
			if assignment.Pinned {
				t.Errorf("%s automatically pinned lesson %d", name, i)
			}
		}
	}
}
