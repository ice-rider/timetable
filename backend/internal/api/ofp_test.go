package api

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestOFPPreferenceSurvivesActivationWithoutReservingRoom(t *testing.T) {
	a := newTestAPI(t)
	d := seed.PortableFromDataset(seed.Build(), "Synthetic OFP")
	item := &d.CurriculumItems[0]
	item.LocationKind = string(domain.SharedFacility)
	item.DisplayRoom = "Display only"
	item.PreferredSlots = []seed.PreferredSlot{{Day: "MO", Period: 2}}
	result := importPortable(t, a, d, "synthetic ofp")
	p, err := a.st.LoadProblemVersion(t.Context(), result.DatasetVersionID)
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(p.Lessons, func(l engine.Lesson) bool { return l.DisplayRoom == "Display only" })
	if idx < 0 {
		t.Fatal("display label lost after activation")
	}
	lesson := p.Lessons[idx]
	if lesson.RequiresRoom() || len(lesson.PreferredSlots) != 1 || lesson.PreferredSlots[0].Period != 2 {
		t.Fatalf("OFP data not preserved: %+v", lesson)
	}
	s := engine.NewSchedule(p)
	evaluator := soft.New(p)
	assignment := engine.Assignment{Placed: true, Room: engine.None, Slot: domain.Slot{Day: domain.Monday, Period: 2}}
	if err := s.Set(int32(idx), assignment); err != nil {
		t.Fatal(err)
	}
	preferred := evaluator.Full(s)[soft.Preferences]
	assignment.Slot.Period = 3
	if err := s.Set(int32(idx), assignment); err != nil {
		t.Fatal(err)
	}
	if evaluator.Full(s)[soft.Preferences] <= preferred {
		t.Fatal("moving away from preferred time should add a soft penalty")
	}
	view := generation.DescribeLesson(p, lesson, assignment)
	if view.Room != "" || view.DisplayRoom != "Display only" {
		t.Fatalf("unexpected location display: %+v", view)
	}
}
