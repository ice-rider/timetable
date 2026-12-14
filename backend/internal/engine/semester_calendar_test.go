package engine

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

func TestCalendarsConfirmedRequiresEveryGroup(t *testing.T) {
	c := calendar.GroupCalendar{Key: "spring", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "B", Confirmed: true}
	s := &Semester{Config: SemesterConfig{Weeks: []int{1}, FirstCycle: "B", GroupCalendars: map[string]calendar.GroupCalendar{"spring": c}}}
	p := &Problem{Groups: []Group{{CalendarKey: "spring"}, {CalendarKey: "other"}}}
	if s.CalendarsConfirmed(p) {
		t.Fatal("missing group calendar accepted")
	}
	p.Groups[1].CalendarKey = "spring"
	if !s.CalendarsConfirmed(p) {
		t.Fatal("confirmed group calendars rejected")
	}
	c.Confirmed = false
	s.Config.GroupCalendars["spring"] = c
	if s.CalendarsConfirmed(p) {
		t.Fatal("unconfirmed group calendar accepted")
	}
	c.Confirmed = true
	c.ExcludedDates = []string{"2027-02-02"}
	s.Config.GroupCalendars["spring"] = c
	if s.CalendarsConfirmed(p) {
		t.Fatal("unsupported date exception approved")
	}
	c.ExcludedDates = nil
	c.EndDate = "2027-02-05"
	c.Key = "other"
	s.Config.GroupCalendars["other"] = c
	p.Groups[1].CalendarKey = "other"
	if s.CalendarsConfirmed(p) {
		t.Fatal("different actual date ranges approved")
	}
}

func TestCalendarDatesRestrictEveryGroupInStream(t *testing.T) {
	in := smallInput()
	in.Groups[0].CalendarKey = "first"
	in.Groups[1].CalendarKey = "second"
	p := mustProblem(t, in)
	first := calendar.GroupCalendar{Key: "first", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A", Confirmed: true}
	second := first
	second.Key = "second"
	second.ExcludedDates = []string{"2027-02-03"}
	s := NewSchedule(p)
	s.Semester = &Semester{Config: SemesterConfig{Weeks: []int{1}, FirstCycle: "A", GroupCalendars: map[string]calendar.GroupCalendar{"first": first, "second": second}}}
	a := Assignment{Placed: true, Slot: domain.Slot{Day: domain.Wednesday, Period: 1}, Room: 0, Weeks: 1}
	if err := s.CanSet(0, a); err == nil {
		t.Fatal("stream accepted on an excluded day for its second group")
	}
	if err := s.CanSet(1, a); err != nil {
		t.Fatalf("single group rejected on its teaching day: %v", err)
	}
	second.ExcludedDates = nil
	s.Semester.Config.GroupCalendars["second"] = second
	if err := s.CanSet(0, a); err != nil {
		t.Fatalf("stream rejected on common teaching day: %v", err)
	}
}

func TestDatedTeacherBlockUsesAbsoluteWeekAndOverridesAllowance(t *testing.T) {
	in := smallInput()
	for i := range in.Groups {
		in.Groups[i].CalendarKey = "spring"
	}
	for i := range in.Teachers {
		in.Teachers[i].DatedBlocks = []DatedTeacherBlock{{Date: "2027-02-10", Period: 2}}
	}
	p := mustProblem(t, in)
	cfg := SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "B", GroupCalendars: map[string]calendar.GroupCalendar{
		"spring": {Key: "spring", StartDate: "2027-02-01", EndDate: "2027-02-14", Weeks: []int{1, 2}, FirstCycle: "B",
			WeekStarts: map[int]string{1: "2027-02-01", 2: "2027-02-08"}},
	}}
	plan := LessonPlan{DatedBlocks: datedBlocks(p, cfg, p.Lessons[0]), Rules: []SlotRule{{Allow: true}}}
	a := Assignment{Placed: true, Slot: domain.Slot{Day: domain.Wednesday, Period: 2}, Weeks: 2}
	if plan.Allows(a) {
		t.Fatal("dated block was bypassed by a permissive rule")
	}
	a.Weeks = 1
	if !plan.Allows(a) {
		t.Fatal("dated block affected another week")
	}
	a.Weeks = 2
	a.Slot.Period = 1
	if !plan.Allows(a) {
		t.Fatal("dated block affected another period")
	}
}
