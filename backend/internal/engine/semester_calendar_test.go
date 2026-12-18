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

func TestGroupSpecificVUCDaysRestrictWholeAndSubgroupLessons(t *testing.T) {
	in := smallInput()
	in.Groups[0].VUCDay, in.Groups[0].VUCDayNote = "MO", "Пн (первая смена)"
	in.Groups[1].VUCDay, in.Groups[1].VUCDayNote = "TH", "Чт (уточнение)"
	for i := range in.Lessons {
		in.Lessons[i].SemesterHours = 2
	}
	in.Disciplines = append(in.Disciplines, Discipline{ID: 3, Name: "Основы военной подготовки"})
	in.Lessons = append(in.Lessons, LessonInput{
		ID: 5, Item: 5, Discipline: 3, Kind: "lecture", Teacher: 1, RoomType: "lecture",
		SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(10)},
	})
	in.Lessons = append(in.Lessons, LessonInput{
		ID: 6, Item: 6, Discipline: 1, Kind: "lecture", Teacher: 2, RoomType: "lecture",
		SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(20)},
	})
	p := mustProblem(t, in)
	semester, err := BuildSemester(p, SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A", VUCDay: "MO"})
	if err != nil {
		t.Fatal(err)
	}
	if semester.Config.VUCDay != "" {
		t.Fatal("legacy global VUC day was not replaced by group assignments")
	}
	if semester.Plans[4].Duration != 0 || semester.Plans[4].EventKind != "external_vuc" {
		t.Fatalf("VUC lesson was scheduled by the engine: %+v", semester.Plans[4])
	}
	monday := Assignment{Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: 2}, Room: 0, Weeks: 1}
	thursday := monday
	thursday.Slot.Day = domain.Thursday
	if semester.Plans[1].Allows(monday) || !semester.Plans[1].Allows(thursday) {
		t.Fatal("group 10's ordinary lesson did not reserve only its Monday")
	}
	if semester.Plans[0].Allows(domainAssignment(domain.Monday, 1)) || semester.Plans[0].Allows(monday) {
		t.Fatal("group 10 subgroup lessons were not restricted for the whole day")
	}
	if semester.Plans[0].Allows(thursday) || !semester.Plans[0].Allows(domainAssignment(domain.Wednesday, 1)) {
		t.Fatal("group 20's day was not restricted independently")
	}
	if semester.Plans[5].Allows(thursday) || !semester.Plans[5].Allows(domainAssignment(domain.Monday, 1)) {
		t.Fatal("group 20 did not retain Monday while its own Thursday was blocked")
	}
}

func domainAssignment(day domain.Day, week int) Assignment {
	return Assignment{Placed: true, Slot: domain.Slot{Day: day, Period: 1}, Room: 0, Weeks: 1 << (week - 1)}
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

func TestMissingIndividualVUCDayRequiresReview(t *testing.T) {
	in := smallInput()
	in.Groups[0].VUCDay = "MO"
	for i := range in.Lessons {
		in.Lessons[i].SemesterHours = 2
	}
	in.Disciplines = append(in.Disciplines, Discipline{ID: 3, Name: "Основы военной подготовки"})
	in.Lessons = append(in.Lessons, LessonInput{
		ID: 5, Item: 5, Discipline: 3, Kind: "lecture", Teacher: 1, RoomType: "lecture", SemesterHours: 2,
		Audience: domain.Audience{domain.WholeGroup(20)},
	})
	p := mustProblem(t, in)
	s, err := BuildSemester(p, SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if !s.ReviewRequired || len(s.Warnings) == 0 {
		t.Fatal("missing required VUC group day did not block approval")
	}
}

func TestAlignedCalendarSubsetsAndExclusions(t *testing.T) {
	in := smallInput()
	in.Groups[0].CalendarKey, in.Groups[1].CalendarKey = "long", "short"
	for i := range in.Lessons {
		in.Lessons[i].SemesterHours = 2
	}
	p := mustProblem(t, in)
	long := calendar.GroupCalendar{Key: "long", StartDate: "2027-02-01", EndDate: "2027-02-28", Weeks: []int{1, 2, 3, 4}, WeekStarts: map[int]string{1: "2027-02-01", 2: "2027-02-08", 3: "2027-02-15", 4: "2027-02-22"}, FirstCycle: "A", Confirmed: true}
	short := calendar.GroupCalendar{Key: "short", StartDate: "2027-02-15", EndDate: "2027-02-28", Weeks: []int{3, 4}, WeekStarts: map[int]string{3: "2027-02-15", 4: "2027-02-22"}, FirstCycle: "A", Confirmed: true, ExcludedDates: []string{"2027-02-17"}}
	cfg := SemesterConfig{Weeks: long.Weeks, FirstCycle: "A", CalendarWeekSubsets: true, GroupCalendars: map[string]calendar.GroupCalendar{"long": long, "short": short}}
	sem, err := BuildSemester(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !sem.CalendarsConfirmed(p) {
		t.Fatal("aligned confirmed subsets rejected")
	}
	if got := sem.Plans[0].Recurrence[0].Weeks; got != 4 {
		t.Fatalf("stream recurrence mask = %d, want week 3", got)
	}
	schedule := NewSchedule(p)
	schedule.Semester = sem
	plan := sem.Plans[0]
	if err := schedule.CanSet(0, plan.Assignment(domain.Slot{Day: domain.Wednesday, Period: 1}, 0, plan.Recurrence[0])); err == nil {
		t.Fatal("excluded actual date accepted")
	}
	short.WeekStarts = map[int]string{3: "2027-02-08", 4: "2027-02-22"}
	short.StartDate = "2027-02-08"
	sem.Config.GroupCalendars["short"] = short
	if sem.CalendarsConfirmed(p) {
		t.Fatal("misaligned dates approved")
	}
}
