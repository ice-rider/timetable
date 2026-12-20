package hard

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestMissingDiagnosticDoesNotReuseObservationAfterDraftEdit(t *testing.T) {
	p, err := engine.NewProblem(engine.Input{
		Grid:        domain.Grid{Days: 2, PeriodsPerDay: 3},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Teacher"}},
		Groups:      []engine.Group{{ID: 1, Name: "Group", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Subject"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, LocationKind: domain.Online, SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 1, Kind: "lab", Teacher: 1, LocationKind: domain.PhysicalRoom, RoomType: "lab", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = sem
	s.MissingReasons = map[domain.LessonID]string{1: "Допустимые слоты исключены по следующим причинам: занят преподаватель"}
	saved := ExplainMissingHours(s, engine.LayerFullTime, true)
	draft := ExplainMissingHours(s, engine.LayerFullTime, false)
	total, _, _ := SemesterWorkloadCoverage(s)
	if len(saved.Items) != 2 || len(draft.Items) != 2 || saved.TotalHours != total || draft.TotalHours != total ||
		saved.Items[0].ReasonCode != "blocked_observed" || draft.Items[0].ReasonCode != "unknown" ||
		draft.Items[1].ReasonCode != "room_domain_empty" || draft.Items[0].SourceStatus != "unknown" {
		t.Fatalf("saved=%+v draft=%+v", saved.Items, draft.Items)
	}
}
