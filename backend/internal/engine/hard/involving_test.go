package hard_test

import (
	"math/rand/v2"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/enginetest"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
)

func TestCheckInvolvingMatchesFullCheck(t *testing.T) {
	r := rand.New(rand.NewPCG(41, 59))
	p, err := engine.NewProblem(enginetest.RandomInput(r, 400))
	if err != nil {
		t.Fatal(err)
	}
	s := enginetest.RandomSchedule(r, p)
	policy := hard.Policy{hard.H7Completeness: hard.Off}
	full := hard.Check(s, policy)
	for range 500 {
		l := int32(r.IntN(len(p.Lessons)))
		got := hard.CheckInvolving(s, policy, l)
		want := hard.Involving(full, l)
		if !sameViolations(got, want) {
			t.Fatalf("lesson %d: scoped check differs\ngot:  %+v\nwant: %+v", l, got, want)
		}
	}
}

func TestSemesterScopedChecksMatchFullCheck(t *testing.T) {
	in := engine.Input{
		Grid:        domain.Grid{Days: 5, PeriodsPerDay: 7},
		Buildings:   []engine.Building{{ID: 1, Name: "B"}},
		Rooms:       []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "class", Capacity: 30}},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "T"}, {ID: 2, Name: "U"}},
		Groups:      []engine.Group{{ID: 1, Name: "G", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "D"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "class", SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 1, Kind: "seminar", Teacher: 2, RoomType: "class", SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 3, Item: 3, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "class", SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
		},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	sem, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1, 2, 3, 4}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = sem
	// Seminar before lecture on another day and an overlapping room/teacher.
	for i, day := range []domain.Day{domain.Tuesday, domain.Monday, domain.Tuesday} {
		plan := sem.Plans[i]
		if err := s.Set(int32(i), plan.Assignment(domain.Slot{Day: day, Period: 2}, 0, plan.Recurrence[0])); err != nil {
			t.Fatal(err)
		}
	}
	full := hard.Check(s, nil)
	for i := range p.Lessons {
		if got, want := hard.CheckInvolving(s, nil, int32(i)), hard.Involving(full, int32(i)); !sameViolations(got, want) {
			t.Fatalf("scoped check differs for lesson %d: %+v / %+v", i, got, want)
		}
	}
}
