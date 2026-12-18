package vucdays

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

func TestNormalizeDayKeepsParentheticalSourceNoteOutsideNormalizedCode(t *testing.T) {
	cases := map[string]string{
		"Пн (первая смена)":     "MO",
		"ВТОРНИК (после обеда)": "TU",
		"среда":                 "WE",
		"Чт.":                   "TH",
		"Пятница":               "FR",
		"Сб (уточнение)":        "SA",
		"Sunday":                "SU",
	}
	for input, want := range cases {
		got, ok := NormalizeDay(input)
		if !ok || got != want {
			t.Errorf("NormalizeDay(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
	for _, input := range []string{"", "()", "неизвестно"} {
		if _, ok := NormalizeDay(input); ok {
			t.Errorf("NormalizeDay(%q) unexpectedly accepted", input)
		}
	}
}

func TestParseReadsExactGroupKeyAndPreservesRawWeekday(t *testing.T) {
	ws := &sheet.Sheet{Name: "source", Cells: map[sheet.Pos]string{
		{Row: 0, Col: 0}: "Группа", {Row: 0, Col: 1}: "День ВУЦ",
		{Row: 1, Col: 0}: "G-01", {Row: 1, Col: 1}: "Пн (первая смена)",
		{Row: 2, Col: 0}: "G-02", {Row: 2, Col: 1}: "Четверг (после 14:00)",
		{Row: 3, Col: 0}: "G-03", {Row: 3, Col: 1}: "неизвестно",
	}, MaxRow: 3}
	result, err := Parse(&sheet.Workbook{Sheets: []*sheet.Sheet{ws}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 2 || len(result.Issues) != 1 || result.Issues[0].Code != "day_unknown" {
		t.Fatalf("unexpected parse result: records=%d issues=%+v", len(result.Records), result.Issues)
	}
	if result.Records[0].GroupKey != "G-01" || result.Records[0].Day != "MO" || result.Records[0].RawDay != "Пн (первая смена)" {
		t.Fatalf("source row was not preserved: %+v", result.Records[0])
	}
}

func TestReviewedCorrectionsResolveOrExcludeOnlyExplicitRows(t *testing.T) {
	ws := &sheet.Sheet{Name: "Synthetic", MaxRow: 2, Cells: map[sheet.Pos]string{
		{Row: 0, Col: 1}: "Пн (уточнение)",
		{Row: 1, Col: 0}: "Old key", {Row: 1, Col: 1}: "Unknown day",
		{Row: 2, Col: 0}: "Inactive group", {Row: 2, Col: 1}: "Чт",
	}}
	wb := &sheet.Workbook{Sheets: []*sheet.Sheet{ws}}
	corrections := []Correction{
		{RowRef: RowRef{Sheet: "Synthetic", Row: 1}, Group: "G-1"},
		{RowRef: RowRef{Sheet: "Synthetic", Row: 2}, Group: "G-2", Day: "TH"},
		{RowRef: RowRef{Sheet: "Synthetic", Row: 3}, Exclude: true},
	}
	result, err := ParseReviewed(wb, corrections)
	if err != nil || len(result.Issues) != 0 || len(result.Records) != 2 {
		t.Fatalf("review: %v, %v", result.Issues, err)
	}
	if result.Records[0].GroupKey != "G-1" || result.Records[0].Day != "MO" || result.Records[1].GroupKey != "G-2" || result.Records[1].Day != "TH" || result.Records[1].RawDay != "Unknown day (уточнено: TH)" {
		t.Fatal("reviewed mappings or source note lost")
	}
	corrections[0].Row = 10
	if _, err := ParseReviewed(wb, corrections); err == nil {
		t.Fatal("nonexistent row correction accepted")
	}
}
