package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestReplacementImpactExcludesMaterializedDrafts(t *testing.T) {
	a := newTestAPI(t)
	if _, err := a.st.Queries.CreateSchedule(t.Context(), "visible schedule"); err != nil {
		t.Fatal(err)
	}
	draft, err := a.st.Queries.CreateSchedule(t.Context(), "hidden draft")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Pool().Exec(t.Context(), `UPDATE schedules SET hidden_draft=true WHERE id=$1`, draft.ID); err != nil {
		t.Fatal(err)
	}
	response := a.must(200, "GET", "/api/dataset/replacement-impact", nil)
	var impact replacementImpact
	response.decode(t, &impact)
	if impact.SchedulesToArchive != 1 {
		t.Fatalf("replacement impact counts %d schedules, want 1 (visible schedule only)", impact.SchedulesToArchive)
	}
}

func TestEmploymentPreviewIgnoresRateForTimetableAvailability(t *testing.T) {
	a := newTestAPI(t)
	base := seed.PortableFromDataset(seed.Build(), "Synthetic employment")
	if len(base.Teachers) < 3 {
		t.Fatal("synthetic dataset needs at least three teachers")
	}
	base.TeacherAvail = nil // exercise imported windows without pre-existing manual overrides
	rows := [][]string{{"ФИО", "Должность по совместительству", "Должность основная", "Ставка по основному месту"}}
	for i, rate := range []string{"1,0", "0,5", "не указана"} {
		rows = append(rows, []string{base.Teachers[i].FullName, "Совместитель", "АУП", rate})
	}
	var result struct {
		Dataset    seed.PortableDataset  `json:"dataset"`
		Findings   []sourceImportFinding `json:"findings"`
		CanReplace bool                  `json:"can_replace"`
	}
	a.must(200, "POST", "/api/dataset/employment/preview", map[string]any{
		"workbook": syntheticEmploymentWorkbook(t, rows), "base": base,
	}).decode(t, &result)
	if !result.CanReplace || len(result.Findings) != 3 {
		t.Fatalf("preview can_replace=%v findings=%+v", result.CanReplace, result.Findings)
	}
	for i, finding := range result.Findings {
		if finding.Status != "ready" {
			t.Errorf("row %d at rate %q rejected: %+v", i+1, rows[i+1][3], finding)
		}
	}
	counts := make(map[string]int)
	for _, availability := range result.Dataset.TeacherAvail {
		counts[availability.Teacher]++
	}
	for i := 0; i < 3; i++ {
		if counts[base.Teachers[i].Key] == 0 {
			t.Errorf("no availability rules imported for %s at rate %q", base.Teachers[i].Key, rows[i+1][3])
		}
	}
}

func syntheticEmploymentWorkbook(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	files := map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Synthetic" r:id="a"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="a" Target="test.xml"/></Relationships>`,
	}
	var cells bytes.Buffer
	for i, row := range rows {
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
		if _, err := f.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
