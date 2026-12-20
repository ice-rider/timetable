package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/externalwindows"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/vucdays"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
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

func TestVUCDayPreviewRequiresExactGroupMatchAndVersionsRawNote(t *testing.T) {
	a := newTestAPI(t)
	base := seed.PortableFromDataset(seed.Build(), "Synthetic VUC")
	first, second := base.Groups[0].Key, base.Groups[1].Key
	// An existing explicit day stays assigned even when absent from a partial workbook.
	base.Groups[2].VUCDay, base.Groups[2].VUCDayNote = "WE", "manually set"
	book := syntheticEmploymentWorkbook(t, [][]string{
		{"Группа", "День ВУЦ"},
		{first, "Пн (первая смена)"},
		{second, "Четверг (после обеда)"},
	})
	var result struct {
		Dataset    seed.PortableDataset  `json:"dataset"`
		Findings   []sourceImportFinding `json:"findings"`
		CanReplace bool                  `json:"can_replace"`
	}
	a.must(200, "POST", "/api/dataset/vuc-days/preview", map[string]any{"workbook": book, "base": base}).decode(t, &result)
	if !result.CanReplace || result.Dataset.Groups[0].VUCDay != "MO" || result.Dataset.Groups[0].VUCDayNote != "Пн (первая смена)" || result.Dataset.Groups[1].VUCDay != "TH" {
		t.Fatalf("unexpected exact group day preview: can_replace=%v", result.CanReplace)
	}
	if result.Dataset.Groups[2].VUCDay != "WE" || result.Dataset.Groups[2].VUCDayNote != "manually set" {
		t.Fatal("absence from a partial workbook erased an explicit base assignment")
	}
	if !slices.ContainsFunc(result.Dataset.SourceNotes, func(note string) bool { return strings.Contains(note, "SHA-256 источника:") }) {
		t.Fatal("source workbook version digest was not preserved")
	}
	version := importPortable(t, a, result.Dataset, "synthetic-vuc-days")
	if version.DatasetVersionID <= 0 {
		t.Fatal("VUC import did not create an immutable dataset version")
	}
	var persisted []struct {
		Name string `json:"name"`
		Day  string `json:"vuc_day"`
		Note string `json:"vuc_day_note"`
	}
	versionResponse := a.must(200, "GET", "/api/groups", nil)
	versionResponse.decode(t, &persisted)
	if !slices.ContainsFunc(persisted, func(group struct {
		Name string `json:"name"`
		Day  string `json:"vuc_day"`
		Note string `json:"vuc_day_note"`
	}) bool {
		return group.Name == first && group.Day == "MO" && group.Note == "Пн (первая смена)"
	}) {
		t.Fatal("group VUC day did not survive dataset activation")
	}

	misspelled := first + "-typo"
	bad := syntheticEmploymentWorkbook(t, [][]string{{"Группа", "День ВУЦ"}, {misspelled, "Понедельник"}})
	result = struct {
		Dataset    seed.PortableDataset  `json:"dataset"`
		Findings   []sourceImportFinding `json:"findings"`
		CanReplace bool                  `json:"can_replace"`
	}{}
	a.must(200, "POST", "/api/dataset/vuc-days/preview", map[string]any{"workbook": bad, "base": base}).decode(t, &result)
	if result.CanReplace || !slices.ContainsFunc(result.Findings, func(f sourceImportFinding) bool { return f.Code == "group_unmatched" && f.Status == "unresolved" }) {
		t.Fatal("unmatched group key was accepted instead of requiring exact mapping")
	}
}

func TestVUCPreviewAcceptsReviewedSourceRowMappings(t *testing.T) {
	a := newTestAPI(t)
	base := seed.PortableFromDataset(seed.Build(), "Synthetic VUC review")
	first, second := base.Groups[0].Key, base.Groups[1].Key
	book := syntheticEmploymentWorkbook(t, [][]string{{"Группа", "День ВУЦ"}, {"", "Пн"}, {"old-key", "Чт"}})
	var result struct {
		Dataset    seed.PortableDataset  `json:"dataset"`
		Findings   []sourceImportFinding `json:"findings"`
		CanReplace bool                  `json:"can_replace"`
	}
	a.must(200, "POST", "/api/dataset/vuc-days/preview", map[string]any{"workbook": book, "base": base}).decode(t, &result)
	if result.CanReplace || !slices.ContainsFunc(result.Findings, func(f sourceImportFinding) bool {
		return f.Row == 2 && f.SourceDay == "Пн" && f.Code == "group_missing"
	}) {
		t.Fatal("missing source row not visible for review")
	}
	a.must(200, "POST", "/api/dataset/vuc-days/preview", map[string]any{"workbook": book, "base": base, "corrections": []vucdays.Correction{{RowRef: vucdays.RowRef{Sheet: "Synthetic", Row: 2}, Group: first}, {RowRef: vucdays.RowRef{Sheet: "Synthetic", Row: 3}, Group: second}}}).decode(t, &result)
	if !result.CanReplace || result.Dataset.Groups[0].VUCDay != "MO" || result.Dataset.Groups[1].VUCDay != "TH" {
		t.Fatal("reviewed corrections could not activate")
	}
	if !slices.ContainsFunc(result.Findings, func(f sourceImportFinding) bool { return f.Code == "row_corrected" && f.Status == "ready" }) {
		t.Fatal("reviewed correction not reported")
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

func TestExternalWindowsReplacementPreservesIndependentAvailability(t *testing.T) {
	a := newTestAPI(t)
	base := seed.PortableFromDataset(seed.Build(), "Synthetic external windows")
	teacher := base.Teachers[0].Key
	base.TeacherAvail = []seed.PortableTeacherAvailability{{Teacher: teacher, Day: 5, Period: 1, Parity: db.ParityEvery, Status: db.AvailabilityUnavailable}}
	input := externalWindowsPreviewInput{
		Base: base, Source: "synthetic-windows", SourceVersion: "1", ExternalTeacherKeys: []string{teacher},
		Windows: []externalwindows.Window{{Teacher: teacher, Day: 2, Start: "00:00", End: "23:59"}},
	}
	preview := func(input externalWindowsPreviewInput) seed.PortableDataset {
		t.Helper()
		var result struct {
			Dataset    seed.PortableDataset `json:"dataset"`
			CanReplace bool                 `json:"can_replace"`
		}
		a.must(200, "POST", "/api/dataset/external-windows/preview", input).decode(t, &result)
		if !result.CanReplace {
			t.Fatal("external window preview rejected")
		}
		return result.Dataset
	}
	first := preview(input)
	if len(first.ExternalTeacherBlocks) == 0 || !slices.Equal(first.TeacherAvail, base.TeacherAvail) {
		t.Fatal("external windows altered manual availability")
	}
	input.Base, input.SourceVersion = first, "2"
	input.Windows = []externalwindows.Window{{Teacher: teacher, Day: 5, Start: "00:00", End: "23:59"}}
	second := preview(input)
	if slices.ContainsFunc(second.ExternalTeacherBlocks, func(block seed.PortableExternalTeacherBlock) bool { return block.Day == 5 }) {
		t.Fatal("stale external blocks survived replacement")
	}
	version := importPortable(t, a, second, "synthetic-external-windows")
	p, err := a.st.LoadProblemVersion(t.Context(), version.DatasetVersionID)
	if err != nil {
		t.Fatal(err)
	}
	teacherIndex := slices.IndexFunc(p.Teachers, func(row engine.Teacher) bool { return row.Name == base.Teachers[0].ShortName })
	if teacherIndex < 0 {
		t.Fatal("teacher not found")
	}
	assertAvail := func(p *engine.Problem, day domain.Day, period uint8, want engine.Availability) {
		t.Helper()
		for _, cell := range p.Grid.Cells(domain.Slot{Day: day, Period: period, Parity: domain.EveryWeek}) {
			if got := p.TeacherAvail(int32(teacherIndex), cell); got != want {
				t.Errorf("day %d period %d availability = %v, want %v", day, period, got, want)
			}
		}
	}
	assertAvail(p, domain.Wednesday, 1, engine.Unavailable)
	assertAvail(p, domain.Saturday, 1, engine.Unavailable)
	assertAvail(p, domain.Saturday, 2, engine.Available)
	teacherID := p.Teachers[teacherIndex].ID
	a.must(200, "PUT", fmt.Sprintf("/api/teachers/%d/availability", teacherID), map[string]any{"entries": []any{}})
	p, err = a.st.LoadProblem(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertAvail(p, domain.Wednesday, 1, engine.Unavailable)
	assertAvail(p, domain.Saturday, 1, engine.Available)
}
