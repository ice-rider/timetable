package api

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestSavedExternalFactsPreserveOffGridClockAndAllDayVUC(t *testing.T) {
	p := &engine.Problem{Groups: []engine.Group{
		{ID: 1, Name: "Synthetic A", CalendarKey: "a", VUCDay: "TH"},
		{ID: 2, Name: "Synthetic B"},
	}}
	events := []engine.ExternalPEInput{
		{SourceID: "synthetic-1", Day: domain.Monday, StartMinute: 740, EndMinute: 830,
			Audience: domain.Audience{domain.WholeGroup(1)}},
		{SourceID: "not-in-this-layer", Day: domain.Monday, StartMinute: 0, EndMinute: 30,
			Audience: domain.Audience{domain.WholeGroup(3)}},
	}
	s := &engine.Schedule{P: p, Semester: &engine.Semester{Config: engine.SemesterConfig{
		Weeks: []int{1, 2, 3},
		GroupCalendars: map[string]calendar.GroupCalendar{
			"a": {Weeks: []int{2, 3}},
		},
		ExternalPE: events,
	}}}
	facts := scheduleExternalFacts(s)
	if len(facts) != 2 {
		t.Fatalf("wanted one OFP and one VUC fact in this layer, got %d", len(facts))
	}
	ofp, vuc := facts[0], facts[1]
	if ofp.Kind != "ofp" || ofp.Day != "MO" || ofp.weekMismatchForTest() || ofp.Start == nil || *ofp.Start != 740 ||
		ofp.End == nil || *ofp.End != 830 || ofp.RoomDisplay != "Зал" || ofp.Date != "" || !ofp.Weekly {
		t.Fatalf("wrong exact outside event: %+v", ofp)
	}
	if vuc.Kind != "vuc" || vuc.Day != "TH" || vuc.weekMismatchForTest() || vuc.Start != nil || vuc.End != nil || vuc.RoomDisplay != "" {
		t.Fatalf("VUC day should have no fabricated clock or room: %+v", vuc)
	}
	s.Semester = nil
	if historical := scheduleExternalFacts(s); len(historical) != 0 {
		t.Fatal("legacy schedule should not invent unstored reservations")
	}
}

func (f scheduleExternalFact) weekMismatchForTest() bool {
	return !slices.Equal(f.Weeks, []int{2, 3}) || !slices.Equal(f.GroupIDs, []int64{1})
}
