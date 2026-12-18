package workload

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func TestWorkloadConvertsTeamsAndAccountsForSourceRows(t *testing.T) {
	s := &sheet.Sheet{Name: "Synthetic", Cells: map[sheet.Pos]string{}, MaxRow: 10, MaxCol: 9}
	write := func(row int, values ...string) {
		for col, value := range values {
			s.Cells[sheet.Pos{Row: row, Col: col}] = value
		}
	}
	write(0, "Поток", "Вид потока", "Тип потока", "Мероприятие", "Нагрузка", "Преподаватель", "Способ деления", "Элемент деления", "Строки", "Состав")
	write(1, "", "", "", "", "", "", "", "", "", "ОБ")
	team := "Alpha A. (Instructor, First) Beta B. (Instructor, Second)"
	event := "Subject (Д № 1234)"
	write(2, "A, B", "ЛБ", "П", event, "36", team, "", "", "12 — A, 1 курс, Program, очн, Д № 123413 — B, 1 курс, Program, заочн", "25")
	write(3, "A, B", "П", "П", event, "36", "", "", "", "15 — A, 1 курс, Program, очн, Д № 123413 — B, 1 курс, Program, заочн", "28")
	write(4, "A, B", "П", "П", event, "36", team, "", "", "15 — A, 1 курс, Program, очн, Д № 123413 — B, 1 курс, Program, заочн", "28")
	write(5, "A", "ЛБ", "ПГ", event, "36", team, "Lab", "One", "6 — A, 1 курс, Program, очн", "6")
	write(6, "A", "ЛБ", "ПГ", event, "36", team, "", "", "7 — A, 1 курс, Program, очн", "7")
	write(7, "C", "Л", "Г", "Other (Д № 1235)", "36", team, "", "", "8 — C, 1 курс, Program, очно-заочн", "8")
	write(8, "C", "Л", "Г", "Practice (ПП № 1235)", "36", team, "", "", "8 — C, 1 курс, Program, очно-заочн", "8")
	write(10, "A", "Л", "Г", event, "36", "", "", "", "15 — A, 1 курс, Program, очн", "15")
	base := seed.PortableFromDataset(seed.Build(), "Synthetic")
	types := Options{RoomTypes: map[db.LessonKind]string{"lecture": "lecture", "seminar": "seminar", "lab": "computer"}, DepartmentKeys: map[string]string{"first": "first", "second": "second"}}
	result, err := Convert(&sheet.Workbook{Sheets: []*sheet.Sheet{s}}, base, types)
	if err != nil {
		t.Fatal(err)
	}
	if result.CanReplace || result.Rows[4].Blocking || !result.Rows[7].Blocking || result.Rows[2].Blocking || result.Rows[6].Blocking {
		t.Fatal("unnamed subgroup assumption or missing teacher classified incorrectly")
	}
	d := result.Dataset
	if len(result.Rows) != 8 || len(d.CurriculumItems) != 5 || len(d.Teachers) != 2 {
		t.Fatalf("unexpected result: %d reports, %d items, %d teachers", len(result.Rows), len(d.CurriculumItems), len(d.Teachers))
	}
	if item := d.CurriculumItems[0]; item.DepartmentKey != "first" || !slices.Equal(item.TeacherIDs, []string{"Alpha A.", "Beta B."}) {
		t.Fatalf("first item team or department: %+v", item)
	}
	if result.Rows[1].TeacherSourceRow != 3 || result.Rows[1].Row != 4 || !slices.Contains(result.Rows[2].Codes, "duplicate") ||
		!slices.Contains(result.Rows[6].Codes, "outside_curriculum") || !slices.Contains(result.Rows[7].Codes, "missing_or_unparsed_teacher") {
		t.Fatalf("unexpected row report: %+v", result.Rows)
	}
	if d.Groups[0].Size != 15 || d.Groups[1].Size != 13 || d.Groups[1].StudyForm != "correspondence" || d.Groups[2].StudyForm != "part_time" ||
		len(d.Subgroups) != 2 || d.Subgroups[0].Size != 6 || d.Subgroups[1].Size != 7 {
		t.Fatalf("unexpected group sizes or forms: %+v, %+v", d.Groups, d.Subgroups)
	}
	if _, err := d.ToDataset(); err != nil {
		t.Fatal(err)
	}
}

func TestUnnamedSubgroupsReusePartByGroupAndSize(t *testing.T) {
	ws := &sheet.Sheet{Name: "Synthetic", MaxRow: 5, MaxCol: 9, Cells: map[sheet.Pos]string{}}
	write := func(row int, values ...string) {
		for col, value := range values {
			ws.Cells[sheet.Pos{Row: row, Col: col}] = value
		}
	}
	write(0, "Поток", "Вид потока", "Тип потока", "Мероприятие", "Нагрузка", "Преподаватель", "Способ деления", "Элемент деления", "Строки", "Состав")
	write(1, "", "", "", "", "", "", "", "", "", "ОБ")
	write(2, "A", "ЛБ", "ПГ", "Math (Д № 1000)", "16", "Alpha A. (Instructor, First)", "", "", "12 — A, 1 курс, Program, очн", "12")
	write(3, "A", "ЛБ", "ПГ", "Math (Д № 1000)", "16", "Alpha A. (Instructor, First)", "", "", "13 — A, 1 курс, Program, очн", "13")
	write(4, "A", "ЛБ", "ПГ", "Physics (Д № 1001)", "16", "Alpha A. (Instructor, First)", "", "", "12 — A, 1 курс, Program, очн", "12")
	write(5, "B", "ЛБ", "ПГ", "Physics (Д № 1001)", "16", "Alpha A. (Instructor, First)", "", "", "12 — B, 1 курс, Program, очн", "12")
	result, err := Convert(&sheet.Workbook{Sheets: []*sheet.Sheet{ws}}, seed.PortableFromDataset(seed.Build(), "Synthetic"), Options{RoomTypes: map[db.LessonKind]string{"lab": "lab"}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.CanReplace || len(result.Dataset.CurriculumItems) != 4 || len(result.Dataset.Subgroups) != 3 {
		t.Fatalf("unexpected materialization: %d items %d subgroups", len(result.Dataset.CurriculumItems), len(result.Dataset.Subgroups))
	}
	items := result.Dataset.CurriculumItems
	if items[0].Audience[0] != items[2].Audience[0] || items[0].Audience[0] == items[1].Audience[0] || items[0].Audience[0] == items[3].Audience[0] {
		t.Fatal("incorrect unnamed subgroup identity")
	}
	if result.Dataset.Groups[0].Size != 25 || len(result.Dataset.SourceNotes) == 0 {
		t.Fatal("incorrect group size or missing assumption")
	}
}
