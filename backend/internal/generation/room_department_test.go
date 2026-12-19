package generation

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
)

func TestDepartmentRoomSelectionPrefersOwnAndFallsBack(t *testing.T) {
	base := engine.LessonInput{ID: 1, Item: 1, Discipline: 1, Kind: "seminar", Teacher: 1, SemesterHours: 2, RoomType: "class", DepartmentKey: "alpha", RequiredEquipment: []string{"screen"}, Audience: domain.Audience{{Group: 1}}}
	other := base
	other.ID, other.Item, other.Teacher, other.Audience = 2, 2, 2, domain.Audience{{Group: 2}}
	p, err := engine.NewProblem(engine.Input{
		Grid:      domain.Grid{Days: 2, PeriodsPerDay: 2},
		Buildings: []engine.Building{{ID: 1, Name: "Synthetic"}},
		Rooms: []engine.RoomInput{
			{ID: 1, Name: "Elsewhere", Building: 1, Type: "class", Capacity: 30, Equipment: []string{"screen"}, DepartmentKeys: []string{"beta"}},
			{ID: 2, Name: "Own", Building: 1, Type: "class", Capacity: 30, Equipment: []string{"screen"}, DepartmentKeys: []string{"alpha"}},
			{ID: 3, Name: "Own without equipment", Building: 1, Type: "class", Capacity: 30, DepartmentKeys: []string{"alpha"}},
		},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "One"}, {ID: 2, Name: "Two"}},
		Groups:      []engine.Group{{ID: 1, Name: "One", Size: 20}, {ID: 2, Name: "Two", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Synthetic"}},
		Lessons:     []engine.LessonInput{base, other},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := compiler.Compile(t.Context(), p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "B", RuleVersion: constraints.Current})
	if err != nil {
		t.Fatal(err)
	}
	a := newSemesterAttempt(p, c.Semester)
	task := c.Tasks[0]
	opt := task.Options[0]
	found, why := a.selectRooms(task, opt, nil)
	if why != "" || found[0].Room != 1 {
		t.Fatalf("expected own room, got %+v, %s", found, why)
	}
	a.historicalRooms = preferences.Aggregate([]preferences.Observation{
		{ActivityID: "1", Day: domain.Monday, Period: 1, Room: "Elsewhere"},
		{ActivityID: "1", Day: domain.Monday, Period: 1, Room: "Own without equipment"},
	})
	found, why = a.selectRooms(task, opt, nil)
	if why != "" || found[0].Room != 0 {
		t.Fatalf("expected confirmed suitable historic room before own department; found %+v: %s", found, why)
	}
	historicalBusy := opt.Assignments[0]
	historicalBusy.Room = 0
	a.place(1, historicalBusy)
	found, why = a.selectRooms(task, opt, nil)
	if why != "" || found[0].Room != 1 {
		t.Fatalf("historical room must not override occupancy; found %+v: %s", found, why)
	}
	a = newSemesterAttempt(p, c.Semester)
	occupied := opt.Assignments[0]
	occupied.Room = 1
	a.place(1, occupied)
	found, why = a.selectRooms(task, opt, nil)
	if why != "" || found[0].Room != 0 {
		t.Fatalf("expected other department's suitable room, got %+v, %s", found, why)
	}
	if view := DescribeLesson(p, p.Lessons[0], found[0]); view.RoomReason == "" {
		t.Fatal("fallback reason was missing")
	}
}
