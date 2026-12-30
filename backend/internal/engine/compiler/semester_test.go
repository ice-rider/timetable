package compiler

import (
	"maps"
	"strings"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
)

func fixture() engine.Input {
	return engine.Input{
		Grid:      domain.Grid{Days: 2, PeriodsPerDay: 2},
		Buildings: []engine.Building{{ID: 1, Name: "Synthetic building"}},
		Rooms: []engine.RoomInput{
			{ID: 1, Name: "Ready", Building: 1, Type: "class", Capacity: 30},
			{ID: 2, Name: "Small", Building: 1, Type: "class", Capacity: 5},
			{ID: 3, Name: "Blocked", Building: 1, Type: "class", Capacity: 30,
				Avail: []engine.SlotAvailability{{Slot: domain.Slot{Day: domain.Monday, Period: 1}, Status: engine.Unavailable}}},
		},
		Teachers: []engine.TeacherInput{{ID: 1, Name: "Teacher",
			Avail: []engine.SlotAvailability{{Slot: domain.Slot{Day: domain.Tuesday, Period: 2}, Status: engine.Unavailable}}}},
		Groups:      []engine.Group{{ID: 1, Name: "Group", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Discipline"}},
		Lessons:     []engine.LessonInput{{ID: 1, Item: 1, Discipline: 1, Kind: "seminar", Teacher: 1, SemesterHours: 2, RoomType: "class", Audience: domain.Audience{{Group: 1}}}},
	}
}

func TestCandidatesMatchBruteForce(t *testing.T) {
	p, err := engine.NewProblem(fixture())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := Compile(t.Context(), p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "B"})
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		Day    domain.Day
		Period uint8
		Room   int32
	}
	want, got := map[key]bool{}, map[key]bool{}
	plan := compiled.Semester.Plans[0]
	for _, slot := range p.Grid.Slots() {
		for i := range p.Rooms {
			s := engine.NewSchedule(p)
			s.Semester = compiled.Semester
			a := plan.Assignment(slot, int32(i), plan.Recurrence[0])
			if s.Set(0, a) == nil && hard.ConflictCount(hard.Check(s, nil)) == 0 {
				want[key{slot.Day, slot.Period, int32(i)}] = true
			}
		}
	}
	for _, option := range compiled.Tasks[0].Options {
		slot := option.Assignments[0].Slot
		for _, room := range option.Rooms[0] {
			k := key{slot.Day, slot.Period, room}
			if got[k] {
				t.Fatalf("duplicate candidate: %+v", k)
			}
			got[k] = true
		}
	}
	if len(want) != 5 || !maps.Equal(want, got) {
		t.Fatalf("compiled %v, brute-force %v", got, want)
	}
}

func TestAllStudyFormsRetainEveryOtherwiseAvailablePair(t *testing.T) {
	p, err := engine.NewProblem(engine.Input{
		Grid: domain.Grid{Days: 6, PeriodsPerDay: 3},
		Groups: []engine.Group{
			{ID: 1, Name: "full-time", Size: 20, StudyForm: "full_time"},
			{ID: 2, Name: "part-time", Size: 20, StudyForm: "part_time"},
			{ID: 3, Name: "correspondence", Size: 20, StudyForm: "correspondence"},
		},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Teacher"}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Synthetic course"}},
		Lessons: []engine.LessonInput{
			{ID: 11, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, SemesterHours: 2, LocationKind: domain.Online, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 12, Item: 2, Discipline: 1, Kind: "lecture", Teacher: 1, SemesterHours: 2, LocationKind: domain.Online, Audience: domain.Audience{domain.WholeGroup(2)}},
			{ID: 13, Item: 3, Discipline: 1, Kind: "lecture", Teacher: 1, SemesterHours: 2, LocationKind: domain.Online, Audience: domain.Audience{domain.WholeGroup(3)}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"full_time", "part_time", "correspondence"} {
		t.Run(form, func(t *testing.T) {
			filtered, err := engine.FilterStudyForms(p, form)
			if err != nil {
				t.Fatal(err)
			}
			compiled, err := Compile(t.Context(), filtered, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"})
			if err != nil {
				t.Fatal(err)
			}
			if len(compiled.Tasks) != 1 || len(compiled.Tasks[0].Options) != 18 {
				t.Fatalf("form %s candidate pairs=%d, want all 6 days × 3 periods", form, len(compiled.Tasks[0].Options))
			}
		})
	}
}

func TestCompileReportsEmptyDomainsAndRejectsFixedConflicts(t *testing.T) {
	in := fixture()
	in.Rooms = in.Rooms[1:2]
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg := engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"}
	compiled, err := Compile(t.Context(), p, cfg)
	if err != nil || len(compiled.EmptyDomains) != 1 || compiled.EmptyDomains[0] != 1 {
		t.Fatalf("got %+v, %v", compiled, err)
	}
	in = fixture()
	other := in.Lessons[0]
	other.ID, other.Item = 2, 2
	in.Lessons = append(in.Lessons, other)
	p, err = engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Fixed = []engine.FixedLesson{{Lesson: 1, Day: "MO", Period: 1, Room: 1, Weeks: []int{1}}, {Lesson: 2, Day: "MO", Period: 1, Room: 1, Weeks: []int{1}}}
	if _, err = Compile(t.Context(), p, cfg); err == nil || !strings.Contains(err.Error(), "fixed events conflict") {
		t.Fatalf("expected fixed conflict, got %v", err)
	}
}

func TestCompilerKeepsAllowedWeekdayWhenFirstDateIsExcluded(t *testing.T) {
	in := fixture()
	in.Groups[0].CalendarKey = "holiday"
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg := engine.SemesterConfig{
		Weeks: []int{1, 2}, FirstCycle: "A", CalendarWeekSubsets: true,
		GroupCalendars: map[string]calendar.GroupCalendar{
			"holiday": {Key: "holiday", StartDate: "2027-02-01", EndDate: "2027-02-14",
				Weeks: []int{1, 2}, WeekStarts: map[int]string{1: "2027-02-01", 2: "2027-02-08"},
				FirstCycle: "A", Confirmed: true, ExcludedDates: []string{"2027-02-01"}},
		},
		Rules: []engine.SlotRule{{Item: 1, Days: []string{"MO"}, Periods: []uint8{2}, Allow: true}},
	}
	c, err := Compile(t.Context(), p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.EmptyDomains) != 0 || len(c.Tasks) != 1 || len(c.Tasks[0].Options) != 1 {
		t.Fatalf("expected one replacement recurrence, got %+v", c)
	}
	s := engine.NewSchedule(p)
	s.Semester = c.Semester
	opt := c.Tasks[0].Options[0]
	a := opt.Assignments[0]
	a.Room = opt.Rooms[0][0]
	if a.Slot.Day != domain.Monday || a.Weeks != 2 || a.Duration != 1 {
		t.Fatalf("incorrect replacement time or load: %+v", a)
	}
	if err := s.Set(0, a); err != nil {
		t.Fatal(err)
	}
	if issues := hard.Check(s, nil); len(issues) != 0 {
		t.Fatalf("solver candidate fails independent hard check: %+v", issues)
	}
}

func TestExternalPEUsesRealMinutesWeeksAndOldSnapshotStaysUnchanged(t *testing.T) {
	in := fixture()
	in.PeriodTimes = []engine.PeriodTime{{Period: 1, StartMinute: 500, EndMinute: 590}, {Period: 2, StartMinute: 600, EndMinute: 690}}
	in.ExternalPE = []engine.ExternalPEInput{{SourceID: "synthetic", Day: domain.Monday, Weeks: 1, StartMinute: 589, EndMinute: 600, DeclaredPeriod: 2, Audience: domain.Audience{domain.WholeGroup(1)}}}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg := engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"}
	old, err := Compile(t.Context(), p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if old.Semester.BlocksExternalPE(0, old.Tasks[0].Options[0].Assignments[0]) {
		t.Fatal("old snapshot acquired new reservation")
	}
	engine.FreezeExternalPE(&cfg, p)
	c, err := Compile(t.Context(), p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range c.Tasks[0].Options {
		a := x.Assignments[0]
		if a.Slot.Day == domain.Monday && a.Slot.Period == 1 {
			t.Fatal("external overlap survived compilation")
		}
	}
	s := engine.NewSchedule(p)
	s.Semester = c.Semester
	plan := c.Semester.Plans[0]
	a := plan.Assignment(domain.Slot{Day: domain.Monday, Period: 1}, 0, plan.Recurrence[0])
	if reason := hard.SemesterPlacementIssue(s, 0, a); reason != "Пересечение с внешним занятием ОФП" {
		t.Fatalf("wrong hard reason %q", reason)
	}
	a.Slot.Period = 2
	if c.Semester.BlocksExternalPE(0, a) {
		t.Fatal("event exactly ending at next bell blocks next period")
	}
	a.Slot.Period = 1
	a.Weeks = 2
	if c.Semester.BlocksExternalPE(0, a) {
		t.Fatal("external event blocked unrelated exact week")
	}
	cfg.ExternalPE[0].Weeks = 0
	tmp, err := Compile(t.Context(), p, cfg)
	if err != nil || !tmp.Semester.ReviewRequired {
		t.Fatalf("unresolved source weeks did not block readiness: %v", err)
	}
	if len(p.Lessons) != 1 || len(tmp.Tasks) != 1 {
		t.Fatal("external event was counted as ordinary load")
	}
}

func TestExternalPEHoldRetainsUnreconciledHours(t *testing.T) {
	in := fixture()
	in.Disciplines[0].Name = "Общая\tфизическая подготовка "
	in.PeriodTimes = []engine.PeriodTime{{Period: 1, StartMinute: 500, EndMinute: 590}, {Period: 2, StartMinute: 600, EndMinute: 690}}
	in.ExternalPE = []engine.ExternalPEInput{{SourceID: "synthetic", Day: domain.Monday, Weeks: 1, StartMinute: 589, EndMinute: 600, DeclaredPeriod: 2, Audience: domain.Audience{domain.WholeGroup(1)}}}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg := engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"}
	engine.FreezeExternalPE(&cfg, p)
	c, err := Compile(t.Context(), p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	plan := c.Semester.Plans[0]
	if !plan.ExternalPEOnHold || !c.Semester.ReviewRequired || plan.Duration == 0 || len(c.Tasks[0].Options) != 0 {
		t.Fatalf("expected held and still active: %+v", plan)
	}
	s := engine.NewSchedule(p)
	s.Semester = c.Semester
	m, _, n := hard.SemesterWorkloadCoverage(s)
	if m != 2 || n != 1 {
		t.Fatalf("held hours were lost or credited: missing=%d active=%d", m, n)
	}
	a := plan.Assignment(domain.Slot{Day: domain.Tuesday, Period: 1}, 0, plan.Recurrence[0])
	if reason := hard.SemesterPlacementIssue(s, 0, a); !strings.Contains(reason, "оставлена на сверку") {
		t.Fatalf("manual hard issue absent: %q", reason)
	}
}
