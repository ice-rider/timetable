package rooms

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

func TestParsePreservesRowsAndEligibility(t *testing.T) {
	wb := workbook([][]string{
		{"Корпус", "Кабинет", "Тип аудитории", "Назначение", "Состояние", "Вместимость", "Ответственное подразделение", "Оснащение"},
		{"1", "101", "Лекционная", "Лекции", "Доступна", "40", "Кафедра математики", "Проектор; доска"},
		{"2", "101", "Лекционная", "Лекции", "Доступна", "40", "Кафедра физики", ""},
		{"1", "102", "Лаборатория", "Практика", "На ремонте", "24", "Кафедра ИТ", "Проектор"},
		{"1", "103", "Семинарская", "Семинары", "Доступна", "неизвестно", "Кафедра ИТ", ""},
		{"1", "104", "Семинарская", "Семинары", "Доступна", "0", "", ""},
		{"1", "", "", "", "", "", "", "пустой кабинет"},
	})

	got := Parse(wb)
	if len(got.Rooms) != 6 {
		t.Fatalf("got %d rows, want 6", len(got.Rooms))
	}
	if got.Rooms[0].Eligible != true || got.Rooms[0].Capacity == nil || *got.Rooms[0].Capacity != 40 || got.Rooms[0].Equipment != "Проектор; доска" {
		t.Fatalf("parsed room = %+v", got.Rooms[0])
	}
	if !got.Rooms[1].Eligible || got.Rooms[1].Equipment != "" {
		t.Fatalf("different-building room should be eligible with empty equipment: %+v", got.Rooms[1])
	}
	if got.Rooms[2].Eligible || got.Rooms[2].StatusCode != "repair" {
		t.Fatalf("repair room should be excluded: %+v", got.Rooms[2])
	}
	if got.Rooms[3].Eligible || got.Rooms[3].Capacity != nil || got.Rooms[3].CapacityRaw != "неизвестно" {
		t.Fatalf("unknown capacity row should be retained and excluded: %+v", got.Rooms[3])
	}
	if got.Rooms[4].Eligible || got.Rooms[4].Capacity != nil || got.Rooms[4].Department != "" {
		t.Fatalf("nonpositive-capacity incomplete row should be retained and excluded: %+v", got.Rooms[4])
	}
	if got.Rooms[5].Eligible || got.Rooms[5].Equipment != "пустой кабинет" {
		t.Fatalf("incomplete row should be retained: %+v", got.Rooms[5])
	}
	if len(got.Issues) < 5 {
		t.Fatalf("got %d reconciliation issues, want at least 5", len(got.Issues))
	}
}

func TestParseExcludesEveryDuplicateWithinBuilding(t *testing.T) {
	got := Parse(workbook([][]string{
		{"Здание", "Номер аудитории", "Тип", "Назначение", "Статус", "Мест", "Кафедра", "Оборудование"},
		{"Корпус А", "201", "Лекция", "Лекции", "рабочая", "30", "Физика", ""},
		{" корпус а ", " 201 ", "Семинарская", "Семинары", "доступна", "24", "Математика", ""},
		{"Корпус Б", "201", "Лекция", "Лекции", "рабочая", "30", "Физика", ""},
	}))
	if len(got.Rooms) != 3 || got.Rooms[0].Eligible || got.Rooms[1].Eligible || !got.Rooms[2].Eligible {
		t.Fatalf("duplicate eligibility = %+v", got.Rooms)
	}
	duplicateIssues := 0
	for _, issue := range got.Issues {
		if issue.Code == "duplicate_room" {
			duplicateIssues++
		}
	}
	if duplicateIssues != 2 {
		t.Fatalf("duplicate issues=%d, want both duplicates", duplicateIssues)
	}
}

func TestParseIgnoresUnknownSheetAndNormalizesStatus(t *testing.T) {
	got := Parse(workbook([][]string{
		{"Инвентарный номер", "Примечание"},
		{"x", "y"},
	}))
	if len(got.Rooms) != 0 {
		t.Fatalf("unrecognized sheet produced rooms: %+v", got.Rooms)
	}
	if statusCode(" В РЕМОНТЕ ") != "repair" {
		t.Fatal("repair status should normalize")
	}
	if statusCode("ИСПРАВНАЯ") != "available" {
		t.Fatal("available status spelling should normalize")
	}
}

func workbook(rows [][]string) *sheet.Workbook {
	s := &sheet.Sheet{Name: "Rooms", Cells: map[sheet.Pos]string{}, MaxRow: len(rows) - 1}
	for row, values := range rows {
		if len(values)-1 > s.MaxCol {
			s.MaxCol = len(values) - 1
		}
		for col, value := range values {
			if value != "" {
				s.Cells[sheet.Pos{Row: row, Col: col}] = value
			}
		}
	}
	return &sheet.Workbook{Sheets: []*sheet.Sheet{s}}
}
