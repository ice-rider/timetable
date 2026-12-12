package historical

import (
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

func TestInspectMixedSheetsReportsPerSheet(t *testing.T) {
	wb := &sheet.Workbook{Sheets: []*sheet.Sheet{
		datedSheet("dated", false),
		compactSheet("compact"),
		ieSheet("ie"),
		weeklySheet("weekly"),
		unknownSheet("unknown"),
	}}
	got := Inspect(wb)
	if len(got.Sheets) != 5 {
		t.Fatalf("reports = %d, want 5", len(got.Sheets))
	}
	want := []Format{FormatDated, FormatCompact, FormatIE, FormatWeekly, FormatUnknown}
	for i, format := range want {
		if got.Sheets[i].Format != format {
			t.Errorf("sheet %q format = %q, want %q", got.Sheets[i].Sheet, got.Sheets[i].Format, format)
		}
	}
	if len(got.Entries) != 7 {
		t.Fatalf("entries = %d, want 7", len(got.Entries))
	}
	date := time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC)
	if got.Entries[0].Date == nil || !got.Entries[0].Date.Equal(date) {
		t.Errorf("dated entry date = %v", got.Entries[0].Date)
	}
	if got.Entries[4].Date != nil {
		t.Errorf("IE entry unexpectedly has date: %v", got.Entries[4].Date)
	}
	if got.Sheets[4].Status != StatusReview {
		t.Errorf("unknown status = %q", got.Sheets[4].Status)
	}
}

func TestParallelBlocksPairGroupsAndSubjects(t *testing.T) {
	s := tableSheet("parallel", [][]string{
		{"Дата", "День", "Пара", "Группа", "Дисциплина", "Преподаватель"},
		{"04.10.2026", "пн", "2", "Б1\nБ2", "Алгебра\nГеометрия", "Иванов\nПетров"},
		{"05.10.2026", "вт", "3", "Б3", "Физика", "Сидоров"},
	})
	r, entries := inspectSheet(s)
	if r.Format != FormatDated || len(entries) != 3 {
		t.Fatalf("format=%s entries=%d report=%+v", r.Format, len(entries), r)
	}
	if entries[0].Groups[0] != "Б1" || entries[0].Discipline != "Алгебра" || entries[0].Teachers[0] != "Иванов" {
		t.Errorf("first parallel entry = %+v", entries[0])
	}
	if entries[1].Groups[0] != "Б2" || entries[1].Discipline != "Геометрия" || entries[1].Teachers[0] != "Петров" {
		t.Errorf("second parallel entry = %+v", entries[1])
	}
}

func TestSingleHeadingDoesNotIdentifyFormat(t *testing.T) {
	s := tableSheet("ambiguous", [][]string{{"Дата", "День", "Пара", "Группа", "Дисциплина"}, {"04.10.2026", "пн", "2", "Б1", "Алгебра"}})
	r, entries := inspectSheet(s)
	if r.Format != FormatUnknown || r.Status != StatusReview || len(entries) != 0 {
		t.Fatalf("report=%+v entries=%v", r, entries)
	}
}

func TestDateIsNotParity(t *testing.T) {
	s := datedSheet("date-parity", false)
	r, entries := inspectSheet(s)
	if r.Status != StatusParsed || len(entries) != 2 {
		t.Fatalf("report=%+v entries=%v", r, entries)
	}
	if entries[0].Date == nil || entries[0].Parity != "odd" {
		t.Errorf("entry date/parity = %v/%q", entries[0].Date, entries[0].Parity)
	}
	if len(entries[0].Exceptions) != 1 || entries[0].Exceptions[0] != "замена" {
		t.Errorf("exceptions = %v", entries[0].Exceptions)
	}
}

func TestPeriodNumbersDoNotConsumeHyphenatedTimes(t *testing.T) {
	for input, want := range map[string]string{"09-00": "09:00", "17-20": "17:20", "08:30 - 10:00": "08:30"} {
		if got := parsePeriod(input); got != 0 {
			t.Errorf("parsePeriod(%q) = %d, want 0", input, got)
		}
		start, _ := parseTime(input)
		if start != want {
			t.Errorf("parseTime(%q) = %q, want %q", input, start, want)
		}
	}
	if got := parsePeriod("№ 9"); got != 9 {
		t.Errorf("parsePeriod numbered pair = %d, want 9", got)
	}
}

func datedSheet(name string, merged bool) *sheet.Sheet {
	return tableSheet(name, [][]string{
		{"Дата", "День", "Номер пары", "Группа", "Дисциплина", "Преподаватель", "Чётность", "Исключения"},
		{"04.10.2026", "пн", "2", "Б1", "Алгебра", "Иванов", "odd", "замена"},
		{"05.10.2026", "вт", "3", "Б1", "Физика", "Петров", "", ""},
	})
}

func compactSheet(name string) *sheet.Sheet {
	s := tableSheet(name, [][]string{
		{"Дата", "Номер пары", "Группа", "Дисциплина", "Преподаватель"},
		{"04.10.2026", "2", "Б1", "Алгебра", "Иванов"},
		{"05.10.2026", "3", "Б1", "Физика", "Петров"},
	})
	s.Merges = []sheet.Range{{From: sheet.Pos{Row: 1, Col: 0}, To: sheet.Pos{Row: 2, Col: 0}}}
	return s
}

func ieSheet(name string) *sheet.Sheet {
	return tableSheet(name, [][]string{
		{"День", "Номер пары", "Группа", "Дисциплина", "Преподаватель"},
		{"пн", "2", "Б1", "Алгебра", "Иванов"},
		{"вт", "3", "Б1", "Физика", "Петров"},
	})
}

func unknownSheet(name string) *sheet.Sheet {
	return tableSheet(name, [][]string{{"Группа", "Дисциплина"}, {"Б1", "Алгебра"}})
}

func weeklySheet(name string) *sheet.Sheet {
	s := tableSheet(name, [][]string{
		{"месяц", "число", "Б1", "время", "аудитория"},
		{"над чертой", "пн", "Практические занятия", "08:30 - 10:00", "101"},
		{"", "", "Алгебра", "", ""},
		{"", "", "Иванов", "", ""},
	})
	return s
}

func tableSheet(name string, rows [][]string) *sheet.Sheet {
	s := &sheet.Sheet{Name: name, Cells: map[sheet.Pos]string{}, MaxRow: -1, MaxCol: -1}
	for r, row := range rows {
		for c, value := range row {
			if value == "" {
				continue
			}
			p := sheet.Pos{Row: r, Col: c}
			s.Cells[p] = value
			s.MaxRow, s.MaxCol = max(s.MaxRow, r), max(s.MaxCol, c)
		}
	}
	return s
}
