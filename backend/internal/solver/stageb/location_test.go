package stageb

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/solver"
)

func TestNoRoomLessonCheckerIgnoresRoomButKeepsTeacherConflict(t *testing.T) {
	p, err := engine.NewProblem(engine.Input{
		Grid:        domain.Grid{Days: 1, PeriodsPerDay: 1},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Teacher"}},
		Groups:      []engine.Group{{ID: 1, Name: "Group", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Subject"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Teacher: 1, Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.Online},
			{ID: 2, Item: 2, Discipline: 1, Teacher: 1, Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.External},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	slot := domain.Slot{Day: 0, Period: 1, Parity: domain.EveryWeek}
	if err := s.Place(0, slot, engine.None); err != nil {
		t.Fatal(err)
	}
	if err := s.Place(1, slot, engine.None); err != nil {
		t.Fatal(err)
	}
	g := solver.NewGraph(p)
	c := newChecker(p, hard.Policy{}, g.Siblings)
	if got := c.local(s, 0); got == 0 {
		t.Fatal("teacher conflict was lost when no room is required")
	}
	violations := hard.Check(s, nil)
	var teacher, missingRoom int
	for _, v := range violations {
		switch v.Rule {
		case hard.H1TeacherBusy:
			teacher++
		case hard.H7Completeness:
			missingRoom++
		}
	}
	if teacher == 0 || missingRoom != 0 {
		t.Fatalf("hard violations = %v, want teacher conflict and no missing-room issue", violations)
	}
}
