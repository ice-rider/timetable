package councils

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

func TestMembersRetainsRowsAndSplitsMultipleCouncils(t *testing.T) {
	s := &sheet.Sheet{Name: "Synthetic", MaxRow: 4, MaxCol: 2, Cells: map[sheet.Pos]string{
		{Row: 0, Col: 1}: "ФИО", {Row: 0, Col: 2}: "Совет",
		{Row: 3, Col: 1}: "Example Instructor", {Row: 3, Col: 2}: "Council A, Council B",
	}}
	got, err := Members(&sheet.Workbook{Sheets: []*sheet.Sheet{s}})
	want := []Member{
		{Sheet: "Synthetic", Row: 4, Teacher: "Example Instructor", Council: "Council A"},
		{Sheet: "Synthetic", Row: 4, Teacher: "Example Instructor", Council: "Council B"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("members = %+v, err = %v", got, err)
	}
}
