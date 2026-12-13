package solver

import (
	"errors"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
)

func TestNoRoomLessonsScheduleWithoutRooms(t *testing.T) {
	in := roomsInput()
	in.Rooms = nil
	for i := range in.Lessons {
		in.Lessons[i].LocationKind = domain.Online
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	g := NewGraph(p)
	for l, slots := range g.Domain {
		if len(slots) == 0 {
			t.Fatalf("non-room lesson %d has empty slot domain with no rooms", l)
		}
	}
	s := engine.NewSchedule(p)
	res := BuildFeasible(g, s, StageAOptions{Seed: 19})
	if !res.Feasible {
		t.Fatalf("no-room dataset is not feasible: unplaced=%v forced=%v violations=%v", res.Unplaced, res.Forced, res.Violations)
	}
	if got := AssignRooms(s); len(got) != 0 {
		t.Fatalf("room assignment reports roomless no-room lessons: %v", got)
	}
	for l, a := range s.Assignments() {
		if !a.Placed || a.Room != engine.None {
			t.Fatalf("lesson %d assignment = %+v, want placed without room", l, a)
		}
	}
}

func TestNoRoomLessonsKeepTeacherConflictEdgesAndViolations(t *testing.T) {
	in := roomsInput()
	in.Rooms = nil
	for i := range in.Lessons {
		in.Lessons[i].LocationKind = domain.External
	}
	in.Lessons[1].Teacher = in.Lessons[0].Teacher
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	g := NewGraph(p)
	if !containsLesson(g.Adj[0], 1) {
		t.Fatal("shared-teacher conflict edge was lost for no-room lessons")
	}
	s := engine.NewSchedule(p)
	slot := domain.Slot{Day: 0, Period: 1, Parity: domain.EveryWeek}
	mustPlace(s, 0, slot, engine.None)
	mustPlace(s, 1, slot, engine.None)
	violations := hard.Check(s, nil)
	var teacher, missingRoom int
	for _, v := range violations {
		switch v.Rule {
		case hard.H1TeacherBusy:
			teacher++
		case hard.H7Completeness:
			if containsLesson(v.Lessons, 0) || containsLesson(v.Lessons, 1) {
				missingRoom++
			}
		}
	}
	if teacher == 0 {
		t.Fatalf("shared teacher conflict disappeared: %v", violations)
	}
	if missingRoom != 0 {
		t.Fatalf("no-room lesson got missing-room violations: %v", violations)
	}
}

func TestNoRoomLessonRejectsRoomAssignment(t *testing.T) {
	in := roomsInput()
	in.Lessons[0].LocationKind = domain.SharedFacility
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	slot := domain.Slot{Day: 0, Period: 1, Parity: domain.EveryWeek}
	if err := s.Place(0, slot, 0); !errors.Is(err, engine.ErrUnknownRoom) {
		t.Fatalf("Place accepted physical room for no-room lesson: %v", err)
	}
}

func containsLesson(lessons []int32, target int32) bool {
	for _, l := range lessons {
		if l == target {
			return true
		}
	}
	return false
}
