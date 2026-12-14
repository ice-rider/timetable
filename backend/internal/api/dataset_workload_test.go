package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/workload"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestWorkloadPreviewUsesVerifiedDepartment(t *testing.T) {
	a := newTestAPI(t)
	a.must(http.StatusOK, http.MethodPut, "/api/departments/first", map[string]string{"name": "First"})
	a.must(http.StatusOK, http.MethodPut, "/api/department-aliases", map[string]any{
		"department_key": "first", "alias": "First Department", "verified": true,
	})
	book := syntheticWorkloadWorkbook(t)
	base := seed.PortableFromDataset(seed.Build(), "Synthetic")
	var result workload.Result
	a.must(http.StatusOK, http.MethodPost, "/api/dataset/workload/preview", map[string]any{
		"workbook": book, "base": base,
		"room_types": map[string]string{"lecture": "lecture", "seminar": "seminar", "lab": "computer"},
	}).decode(t, &result)
	if len(result.Rows) != 1 || result.Rows[0].Status != "imported" || result.Rows[0].Row != 3 {
		t.Fatalf("unexpected report: %+v", result.Rows)
	}
	if len(result.Dataset.CurriculumItems) != 1 || result.Dataset.CurriculumItems[0].DepartmentKey != "first" {
		t.Fatalf("verified department was not imported: %+v", result.Dataset.CurriculumItems)
	}
	importPortable(t, a, result.Dataset, "synthetic workload")
}

func syntheticWorkloadWorkbook(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	files := map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Synthetic" r:id="a"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="a" Target="test.xml"/></Relationships>`,
	}
	var cells bytes.Buffer
	for i, row := range [][]string{
		{"Поток", "Вид потока", "Тип потока", "Мероприятие", "Нагрузка", "Преподаватель", "Строки", "Состав"},
		{"", "", "", "", "", "", "", "ОБ"},
		{"A", "Л", "Г", "Subject (Д № 1234)", "36", "Alpha A. (Instructor, First Department) Beta B. (Instructor, Other)", "12 — A, 1 курс, Program, очн", "12"},
	} {
		fmt.Fprintf(&cells, `<row r="%d">`, i+1)
		for col, value := range row {
			fmt.Fprintf(&cells, `<c r="%c%d" t="inlineStr"><is><t>%s</t></is></c>`, 'A'+col, i+1, value)
		}
		cells.WriteString("</row>")
	}
	files["xl/test.xml"] = "<worksheet><sheetData>" + cells.String() + "</sheetData></worksheet>"
	for path, value := range files {
		f, err := w.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
