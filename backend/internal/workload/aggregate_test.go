package workload

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/ttx"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestFromBatchConvertsWeeklyRhythmToSemesterHours(t *testing.T) {
	batch := &ttx.Batch{
		Source: ttx.Source{File: "sample.xls"},
		Periods: []ttx.Period{
			{N: 1, Start: "08:30", End: "10:00"},
			{N: 2, Start: "10:10", End: "11:40"},
		},
		Groups:   []ttx.Group{{Key: "Б26-071-1"}, {Key: "Б26-071-2"}},
		Teachers: []ttx.Teacher{{Key: "Иванов И.И."}},
		Rooms:    []ttx.Room{{Key: "1-101", Building: "1", Type: "lecture"}},
		Lessons: []ttx.Lesson{
			{
				ID: 1, Day: "mon", Period: 1, Parity: "every", LessonType: "lecture",
				Discipline: "Математика", Teachers: []string{"Иванов И.И."}, Room: "1-101",
				Audience: []ttx.Member{{Group: "Б26-071-1"}, {Group: "Б26-071-2"}},
			},
			{
				ID: 2, Day: "tue", Period: 1, Parity: "odd", LessonType: "practice",
				Discipline: "Физика", Teachers: []string{"Иванов И.И."}, Room: "1-101",
				Audience: []ttx.Member{{Group: "Б26-071-1"}},
			},
			{
				ID: 3, Day: "tue", Period: 2, Parity: "even", LessonType: "practice",
				Discipline: "Физика", Teachers: []string{"Иванов И.И."}, Room: "1-101",
				Audience: []ttx.Member{{Group: "Б26-071-1"}},
			},
			{
				ID: 4, Day: "wed", Period: 2, Parity: "odd", LessonType: "lab",
				Discipline: "Химия", Teachers: []string{"Иванов И.И."}, Room: "1-101",
				Audience: []ttx.Member{{Group: "Б26-071-2"}},
			},
		},
	}

	got, err := FromBatch(batch, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got.TimeGrid.Days != 6 || got.TimeGrid.PeriodsPerDay != 2 {
		t.Fatalf("time grid = %+v", got.TimeGrid)
	}
	if len(got.CurriculumItems) != 3 {
		t.Fatalf("curriculum items = %d, want 3", len(got.CurriculumItems))
	}
	if got.SemesterWeeks != 18 {
		t.Fatalf("semester weeks = %d, want 18", got.SemesterWeeks)
	}
	math := findLoad(t, got, "Математика")
	if math.SemesterHours != 36 || len(math.Audience) != 2 {
		t.Errorf("weekly stream load = %+v", math)
	}
	physics := findLoad(t, got, "Физика")
	if physics.SemesterHours != 36 {
		t.Errorf("alternating load = %+v", physics)
	}
	chemistry := findLoad(t, got, "Химия")
	if chemistry.SemesterHours != 18 {
		t.Errorf("odd-week-only load = %+v", chemistry)
	}
	if got.Groups[0].Course != 1 || got.Groups[0].Size != defaultGroupSize {
		t.Errorf("synthetic group defaults = %+v", got.Groups[0])
	}
	if len(got.Rooms) != 1 || got.Rooms[0].Capacity != 60 {
		t.Errorf("synthetic rooms = %+v", got.Rooms)
	}
}

func TestFromBatchPreservesTeacherTeamsWithoutMultiplyingGroupHours(t *testing.T) {
	batch := &ttx.Batch{
		Source:  ttx.Source{File: "synthetic-teams.xls"},
		Periods: []ttx.Period{{N: 1, Start: "08:30", End: "10:00"}},
		Groups:  []ttx.Group{{Key: "Б26-071-1"}},
		Lessons: []ttx.Lesson{
			{
				ID: 1, Day: "mon", Period: 1, Parity: "every", LessonType: "lecture",
				Discipline: "Synthetic shared lecture", Teachers: []string{"Synthetic Teacher B", "Synthetic Teacher A"},
				Audience: []ttx.Member{{Group: "Б26-071-1"}},
			},
			{
				ID: 2, Day: "tue", Period: 1, Parity: "every", LessonType: "lecture",
				Discipline: "Synthetic shared lecture", Teachers: []string{"Synthetic Teacher B", "Synthetic Teacher A"},
				Audience: []ttx.Member{{Group: "Б26-071-1"}},
			},
			{
				ID: 3, Day: "wed", Period: 1, Parity: "odd", LessonType: "lab",
				Discipline: "Synthetic reserved lab", Teachers: []string{"Synthetic Teacher B", "Synthetic Teacher A"},
				Audience: []ttx.Member{{Group: "Б26-071-1"}},
			},
		},
	}

	got, err := FromBatch(batch, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.CurriculumItems) != 2 {
		t.Fatalf("curriculum items = %d, want one per team/discipline", len(got.CurriculumItems))
	}
	lecture := findLoad(t, got, "Synthetic shared lecture")
	if lecture.TeacherMode != "joint" || len(lecture.TeacherIDs) != 2 {
		t.Errorf("joint lecture team was not preserved")
	}
	if got.Teachers[teacherIndexForKey(t, got, lecture.TeacherIDs[0])].FullName != "Synthetic Teacher B" ||
		got.Teachers[teacherIndexForKey(t, got, lecture.TeacherIDs[1])].FullName != "Synthetic Teacher A" {
		t.Errorf("joint teacher order did not match the source order")
	}
	if lecture.Teacher != lecture.TeacherIDs[0] {
		t.Errorf("legacy teacher field is not the first joint teacher")
	}
	if lecture.SemesterHours != 72 {
		t.Errorf("joint lecture group load = %d semester hours, want 72 counted once per observed lesson", lecture.SemesterHours)
	}
	lab := findLoad(t, got, "Synthetic reserved lab")
	if lab.TeacherMode != "reserved_all" || len(lab.TeacherIDs) != 2 {
		t.Errorf("laboratory reservation team was not preserved")
	}
}

func TestFromBatchSkipsEmptyTeamsAndDeduplicatesTeacherNamesInOrder(t *testing.T) {
	batch := &ttx.Batch{
		Source:  ttx.Source{File: "synthetic-team-order.xls"},
		Periods: []ttx.Period{{N: 1, Start: "08:30", End: "10:00"}},
		Groups:  []ttx.Group{{Key: "Б26-071-1"}},
		Lessons: []ttx.Lesson{
			{ID: 1, Parity: "every", LessonType: "lecture", Discipline: "Synthetic empty team", Audience: []ttx.Member{{Group: "Б26-071-1"}}},
			{ID: 2, Parity: "every", LessonType: "lecture", Discipline: "Synthetic ordered team", Teachers: []string{"Synthetic Teacher B", "Synthetic Teacher A", "Synthetic Teacher B"}, Audience: []ttx.Member{{Group: "Б26-071-1"}}},
		},
	}

	got, err := FromBatch(batch, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.CurriculumItems) != 1 {
		t.Fatalf("curriculum items = %d, want only the non-empty team", len(got.CurriculumItems))
	}
	item := got.CurriculumItems[0]
	if len(item.TeacherIDs) != 2 || item.TeacherMode != "joint" || item.Teacher != item.TeacherIDs[0] {
		t.Fatalf("synthetic ordered team was not normalized")
	}
	if got.Teachers[teacherIndexForKey(t, got, item.TeacherIDs[0])].FullName != "Synthetic Teacher B" ||
		got.Teachers[teacherIndexForKey(t, got, item.TeacherIDs[1])].FullName != "Synthetic Teacher A" {
		t.Errorf("teacher order/deduplication did not preserve first source occurrence")
	}
}

func teacherIndexForKey(t *testing.T, dataset seed.PortableDataset, key string) int {
	t.Helper()
	for i, teacher := range dataset.Teachers {
		if teacher.Key == key {
			return i
		}
	}
	t.Fatalf("synthetic teacher key not found")
	return -1
}

func findLoad(t *testing.T, dataset seed.PortableDataset, discipline string) seed.PortableCurriculumItem {
	t.Helper()
	for _, item := range dataset.CurriculumItems {
		for _, d := range dataset.Disciplines {
			if item.Discipline == d.Key && d.Name == discipline {
				return item
			}
		}
	}
	t.Fatalf("cannot find load %q", discipline)
	return seed.PortableCurriculumItem{}
}
