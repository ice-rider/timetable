package hard

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestSpringOnlinePEGroupRowsMayShareTheirSingleTeacher(t *testing.T) {
	in := engine.Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []engine.Building{{ID: 1, Name: "B"}},
		Rooms:     []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "gym", Capacity: 100}},
		Teachers:  []engine.TeacherInput{{ID: 1, Name: "PE teacher"}},
		Groups: []engine.Group{
			{ID: 1, Name: "B3-1", Course: 3, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20},
			{ID: 2, Name: "B3-2", Course: 3, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20},
		},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Физическая культура и спорт"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "gym", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "gym", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(2)}},
		},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	semester, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A", SecondHalf: true})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = semester
	for i, plan := range semester.Plans {
		a := plan.Assignment(domain.Slot{Day: domain.Saturday, Period: 7}, engine.None, plan.Recurrence[0])
		if err := s.Set(int32(i), a); err != nil {
			t.Fatal(err)
		}
	}
	if issues := Check(s, nil); len(issues) != 0 {
		t.Fatalf("single concurrent online PE event produced conflicts: %+v", issues)
	}
}
