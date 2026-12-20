package historical

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

func TestMergedTimeBlocks(t *testing.T) {
	for _, tc := range []struct {
		month, label string
		format       Format
	}{
		{"Март", "2 Пн", FormatDated}, {"", "Пн (над чертой)", FormatCompact},
	} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for name, data := range map[string]string{
			"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Test" r:id="a"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="a" Target="test.xml"/></Relationships>`,
			"xl/test.xml": fmt.Sprintf(`<worksheet><sheetData>
 <row><c r="A1"><v>Месяц</v></c><c r="C1"><v>G</v></c><c r="D1"><v>Время</v></c><c r="E1"><v>Ауд.</v></c></row>
 <row><c r="A2"><v>%s</v></c><c r="B2"><v>%s</v></c><c r="C2"><v>Лекции</v></c><c r="D2"><v>17-20</v></c></row>
 <row><c r="C3"><v>Course</v></c></row>
 <row><c r="C4"><v>Teacher</v></c></row>
 </sheetData><mergeCells><mergeCell ref="A2:A4"/><mergeCell ref="B2:B4"/><mergeCell ref="D2:D4"/></mergeCells></worksheet>`, tc.month, tc.label),
		} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		wb, err := sheet.Read(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		got := Inspect(wb)
		if len(got.Entries) != 1 || got.Sheets[0].Format != tc.format {
			t.Fatalf("%+v", got.Sheets)
		}
		e := got.Entries[0]
		if e.Discipline != "Course" || e.StartTime != "17:20" || e.Date != nil || (tc.format == FormatDated && (e.DateLabel == "" || e.Parity != "")) || (tc.format == FormatCompact && e.Parity != "odd") {
			t.Fatalf("%+v", e)
		}
	}
}

func TestNumberedGroupBlocks(t *testing.T) {
	s := tableSheet("pairs", [][]string{
		{"", "", "", "", "", "A", "", "", "", "", "B"},
		{"День", "№ пары", "", "", "Неделя", "Дисциплина", "Вид", "Преподаватель", "Ауд.", "", "Дисциплина", "Вид", "Преподаватель", "Ауд."},
		{"пн", "2", "10-10", "11-40", "?", "Course A", "", "T1", "R1", "", "Course B", "", "T2", "R2"},
	})
	got := Inspect(&sheet.Workbook{Sheets: []*sheet.Sheet{s}})
	if len(got.Entries) != 2 || got.Entries[1].Groups[0] != "B" || got.Entries[0].Period != 2 || got.Sheets[0].Status != StatusReview {
		t.Fatalf("%+v", got)
	}
}
