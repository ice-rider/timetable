package engine

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

func TestFilterStudyFormsKeepsStableLessonsAndOnlySelectedAudience(t *testing.T) {
	p, err := NewProblem(Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []Building{{ID: 1, Name: "Campus"}},
		Teachers:  []TeacherInput{{ID: 1, Name: "Teacher", Avail: []SlotAvailability{{Slot: domain.Slot{Day: domain.Monday, Period: 1, Parity: domain.OddWeek}, Status: Unavailable}}}},
		Groups: []Group{
			{ID: 10, Name: "FT", Size: 20, StudyForm: "full_time"},
			{ID: 11, Name: "PT", Size: 12, StudyForm: "part_time"},
			{ID: 12, Name: "COR", Size: 8, StudyForm: "correspondence"},
		},
		Disciplines: []Discipline{{ID: 4, Name: "Subject"}},
		Lessons: []LessonInput{{
			ID: 99, Item: 88, Discipline: 4, Kind: "lecture", Teacher: 1,
			Audience: domain.Audience{domain.WholeGroup(10), domain.WholeGroup(11), domain.WholeGroup(12)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := FilterStudyForms(p, "full_time", "part_time")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Groups) != 2 || len(filtered.Lessons) != 1 || filtered.Lessons[0].ID != 99 || len(filtered.Lessons[0].Units) != 2 {
		t.Fatalf("filtered dimensions/groups = %d/%d/%d", len(filtered.Groups), len(filtered.Lessons), len(filtered.Lessons[0].Units))
	}
	if filtered.Lessons[0].Units[0] == filtered.Lessons[0].Units[1] {
		t.Fatal("lesson audience units collapsed")
	}
	cell := filtered.Grid.Cells(domain.Slot{Day: domain.Monday, Period: 1, Parity: domain.OddWeek})[0]
	if filtered.TeacherAvail(0, cell) != Unavailable {
		t.Fatal("teacher availability was lost")
	}
	if _, ok := filtered.LessonIndex(99); !ok {
		t.Fatal("persistent lesson ID was not retained")
	}
}

func TestStudyFormLayerComposition(t *testing.T) {
	for _, tc := range []struct {
		layer StudyFormLayer
		want  []string
	}{
		{LayerFullTime, []string{"full_time"}},
		{LayerFullTimeAndPartTime, []string{"full_time", "part_time"}},
		{LayerAllForms, []string{"full_time", "part_time", "correspondence"}},
	} {
		got, err := tc.layer.Forms()
		if err != nil || len(got) != len(tc.want) {
			t.Fatalf("Forms(%q) = %v, %v", tc.layer, got, err)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("Forms(%q) = %v, want %v", tc.layer, got, tc.want)
			}
		}
	}
}
