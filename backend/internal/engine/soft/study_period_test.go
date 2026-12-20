package soft

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestExactStudyPeriodFavorsActualGrid(t *testing.T) {
	g := engine.Group{StudyForm: "full_time", EducationLevel: "master", Course: 1}
	for _, grid := range []int{3, 5, 6, 7, 8} {
		target := min(6, grid)
		if exactGroupStudyPeriod(g, domain.Monday, target, grid) != 0 ||
			exactGroupStudyPeriod(g, domain.Monday, target-1, grid) <= 0 {
			t.Fatalf("grid %d does not favor %d", grid, target)
		}
	}
	if exactGroupStudyPeriod(g, domain.Saturday, 1, 7) <= exactGroupStudyPeriod(g, domain.Saturday, 7, 7) {
		t.Fatal("an early Saturday cannot avoid the graduate time preference")
	}
	g.Course = 0
	if exactGroupStudyPeriod(g, domain.Monday, 1, 7) != 0 {
		t.Fatal("unknown graduate course was given a time preference")
	}
	g.Course, g.EducationLevel = 1, "bachelor"
	for period := 2; period <= 7; period++ {
		if exactGroupStudyPeriod(g, domain.Monday, period, 7) <= exactGroupStudyPeriod(g, domain.Monday, period-1, 7) {
			t.Fatal("early undergraduate preference is not monotonic")
		}
	}
	g.Course = 4
	for period := 2; period <= 7; period++ {
		if difference := exactGroupStudyPeriod(g, domain.Monday, period-1, 7) -
			exactGroupStudyPeriod(g, domain.Monday, period, 7); difference != 1 {
			t.Fatalf("senior preference at %d should fall by one point, got %d", period, difference)
		}
	}
	g.Course = 0
	if exactGroupStudyPeriod(g, domain.Monday, 7, 7) != 0 {
		t.Fatal("unknown course was given a time preference")
	}
}

func TestExactStudyPeriodCountsWeeksInFullAndMoveScopes(t *testing.T) {
	p := fixture(t, lesson(1, 1, 1, "seminar"))
	p.Groups[0].StudyForm, p.Groups[0].EducationLevel, p.Groups[0].Course = "full_time", "master", 1
	p.Lessons[0].SemesterHours = 4
	s := engine.NewSchedule(p)
	calendar, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A", ExactStudyPeriod: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Semester = calendar
	plan := calendar.Plans[0]
	slot := domain.Slot{Day: domain.Monday, Period: 1}
	before := plan.Assignment(slot, semA, plan.Recurrence[0])
	slot.Period = 6
	after := plan.Assignment(slot, semA, plan.Recurrence[0])
	e := New(p)
	var scopes ScopeSet
	e.AddLesson(&scopes, 0, before)
	e.AddLesson(&scopes, 0, after)
	if err := s.Set(0, before); err != nil {
		t.Fatal(err)
	}
	if got := e.Full(s)[StudyPeriod]; got != 80 || e.Measure(s, &scopes)[StudyPeriod] != got {
		t.Fatalf("expected two actual early periods in both scoring paths, got %d", got)
	}
	if err := s.Set(0, after); err != nil {
		t.Fatal(err)
	}
	if got := e.Full(s)[StudyPeriod]; got != 0 || e.Measure(s, &scopes)[StudyPeriod] != got {
		t.Fatalf("expected zero for two late periods in both scoring paths, got %d", got)
	}
}

func TestExactStudyPeriodDoesNotDoubleCountOverlappingDivisions(t *testing.T) {
	p := fixture(t, lesson(1, 1, 1, "seminar"))
	p.Groups[0].Size, p.Groups[0].StudyForm, p.Groups[0].EducationLevel, p.Groups[0].Course = 20, "full_time", "master", 1
	p.Groups = append(p.Groups, engine.Group{ID: 2, Size: 20, StudyForm: "part_time"})
	p.Units = []engine.Unit{
		{Group: 0, Division: 0, Part: 1, Size: 10},
		{Group: 0, Division: 1, Part: 1, Size: 10},
		{Group: 1, Division: engine.None, Size: 20},
	}
	p.Lessons[0].Units = []int32{0, 1, 2}
	e := New(p)
	if got := e.exactStudyPeriodPenalty(0, domain.Monday, 1); got != 13 {
		t.Fatalf("expected 40*10/(10+20) with overlapping divisions, got %d", got)
	}
}

func TestConstructionStudyPeriodBands(t *testing.T) {
	for _, tc := range []struct {
		name, form, level string
		course, periods   int
		want              []int
	}{
		{"junior", "full_time", "bachelor", 2, 7, []int{0, 0, 1, 2, 7, 11, 15, 19}},
		{"fourth", "full_time", "specialist", 4, 7, []int{0, 3, 2, 1, 0, 0, 0, 0}},
		{"master", "full_time", "master", 1, 7, []int{0, 40, 32, 24, 16, 8, 0, 0}},
		{"master shorter grid", "full_time", "master", 1, 5, []int{0, 32, 24, 16, 8, 0}},
		{"unknown", "full_time", "master", 0, 7, make([]int, 8)},
		{"part time", "part_time", "master", 1, 7, make([]int, 8)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := fixture(t, lesson(1, 1, 1, "seminar"))
			p.Grid.PeriodsPerDay = uint8(tc.periods)
			p.Groups[0].StudyForm, p.Groups[0].EducationLevel, p.Groups[0].Course = tc.form, tc.level, tc.course
			if got := New(p).ConstructionStudyPeriodPenalties(0); !slices.Equal(got, tc.want) {
				t.Fatalf("construction costs=%v, want %v", got, tc.want)
			}
		})
	}
}
