package generation

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
)

func TestVUCCapacityReports65RequiredAgainst56WeeklyDaySlots(t *testing.T) {
	const required = 65
	const weeks = 8
	p := &engine.Problem{
		Grid:        domain.Grid{Days: 5, PeriodsPerDay: 7},
		Teachers:    []engine.Teacher{{ID: 1, Name: "Synthetic VUC teacher"}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Основы военной подготовки"}},
		Lessons:     make([]engine.Lesson, required),
	}
	semester := &engine.Semester{Config: engine.SemesterConfig{Weeks: make([]int, weeks)}, Plans: make([]engine.LessonPlan, required)}
	for w := range weeks {
		semester.Config.Weeks[w] = w + 1
	}
	compiled := &compiler.CompiledProblem{Semester: semester, Tasks: make([]compiler.Task, required)}
	for i := range required {
		p.Lessons[i] = engine.Lesson{ID: domain.LessonID(i + 1), Discipline: 0, Teachers: []int32{0}}
		week := i%weeks + 1
		semester.Plans[i].Recurrence = []engine.Recurrence{{Weeks: uint64(1) << (week - 1)}}
		task := compiler.Task{Lessons: [2]int32{int32(i), engine.None}, Count: 1}
		for w := 1; w <= weeks; w++ {
			for period := uint8(1); period <= p.Grid.PeriodsPerDay; period++ {
				task.Options = append(task.Options, compiler.Candidate{Assignments: [2]engine.Assignment{{
					Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: period}, Room: engine.None,
					Weeks: uint64(1) << (w - 1), Duration: 1,
				}}})
			}
		}
		compiled.Tasks[i] = task
	}
	got := vucTeacherCapacity(p, compiled, engine.SemesterConfig{Weeks: semester.Config.Weeks, VUCDay: "MO"})
	if len(got) != 1 || got[0].RequiredPairs != 65 || got[0].AvailablePairs != 56 || got[0].Deficit != 9 {
		t.Fatalf("teacher capacity = %+v, want 65 required, 56 available and deficit 9", got)
	}
}
