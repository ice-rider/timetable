package reconciliation

import (
	"strings"
	"testing"
)

func TestAnalyzeTeachersReportsBlockingAndWarningFindings(t *testing.T) {
	rows := []TeacherRow{
		{Source: "synthetic.xlsx", Sheet: "Load", Row: 4, Discipline: "Алгебра"},
		{Source: "synthetic.xlsx", Sheet: "Load", Row: 5, Discipline: "Физика", Teacher: "Иванов И.И.", TeacherInherited: true},
		{Source: "synthetic.xlsx", Sheet: "Load", Row: 6, Discipline: "История", Teacher: " Петров П.П. "},
	}
	got := AnalyzeTeachers(rows, 11, 21, "full-time", nil)
	if len(got) != 2 {
		t.Fatalf("expected 2 findings, got %d: %#v", len(got), got)
	}

	missing, inherited := got[0], got[1]
	if missing.Code != CodeTeacherRequired || missing.Severity != SeverityBlocking || missing.State != StateOpen {
		t.Fatalf("unexpected missing-teacher issue: %#v", missing)
	}
	if inherited.Code != CodeTeacherInherited || inherited.Severity != SeverityWarning {
		t.Fatalf("unexpected inherited-teacher issue: %#v", inherited)
	}
	for _, issue := range got {
		if issue.DocumentVersionID != 11 || issue.DatasetVersionID != 21 || issue.Layer != "full-time" {
			t.Errorf("version/layer metadata missing: %#v", issue)
		}
		if issue.Description == "" {
			t.Errorf("description must be non-empty and must not interpolate empty labels: %#v", issue)
		}
		for _, privateText := range []string{"Иванов И.И.", "Физика", "Алгебра"} {
			if strings.Contains(issue.Description, privateText) {
				t.Errorf("description contains row-specific data %q: %#v", privateText, issue)
			}
		}
	}
}

func TestAnalyzeTeachersPreservesDecisionsAndRequestsRecheckAfterDocumentChange(t *testing.T) {
	row := TeacherRow{Source: "synthetic.xlsx", Sheet: "Load", Row: 4, Discipline: "Алгебра"}
	first := AnalyzeTeachers([]TeacherRow{row}, 11, 21, "layer-a", nil)
	first[0].State = StateResolved

	sameDocument := AnalyzeTeachers([]TeacherRow{row}, 11, 22, "layer-a", first)
	if len(sameDocument) != 1 || sameDocument[0].State != StateResolved {
		t.Fatalf("same-document manual decision was not retained: %#v", sameDocument)
	}

	newDocument := AnalyzeTeachers([]TeacherRow{row}, 12, 23, "layer-a", first)
	if len(newDocument) != 1 || newDocument[0].State != StateRecheck {
		t.Fatalf("changed document did not request a recheck: %#v", newDocument)
	}
	if newDocument[0].DocumentVersionID != 12 || newDocument[0].DatasetVersionID != 23 {
		t.Fatalf("new finding has stale version references: %#v", newDocument[0])
	}
	if !BlocksLayer(newDocument, "layer-a") {
		t.Fatal("recheck blocking issue should block the new layer")
	}

	stillChanged := AnalyzeTeachers([]TeacherRow{row}, 13, 24, "layer-a", newDocument)
	if len(stillChanged) != 1 || stillChanged[0].State != StateRecheck {
		t.Fatalf("recheck state was not retained after another document replacement: %#v", stillChanged)
	}
}

func TestAnalyzeTeachersIsDeterministicAndDoesNotDuplicateOnRepeat(t *testing.T) {
	row := TeacherRow{Source: "synthetic.xlsx", Sheet: "Load", Row: 7, Discipline: "Химия"}
	rows := []TeacherRow{row, row}
	first := AnalyzeTeachers(rows, 1, 2, "layer-a", nil)
	second := AnalyzeTeachers(rows, 1, 3, "layer-a", first)
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("repeated analysis produced duplicates: first=%d second=%d", len(first), len(second))
	}
	if Key(first[0]) != Key(second[0]) {
		t.Fatalf("key changed between dataset versions: %q != %q", Key(first[0]), Key(second[0]))
	}
	if remaining := AnalyzeTeachers([]TeacherRow{{
		Source: row.Source, Sheet: row.Sheet, Row: row.Row, Discipline: row.Discipline, Teacher: "Сидоров С.С.",
	}}, 2, 4, "layer-a", first); len(remaining) != 0 {
		t.Fatalf("resolved source issue should disappear from the new version: %#v", remaining)
	} else if BlocksLayer(remaining, "layer-a") {
		t.Fatal("disappeared source issue must not block the new version")
	}
}

func TestBlocksLayerOnlyForUnresolvedBlockingFindings(t *testing.T) {
	issues := []Issue{
		{Layer: "one", Severity: SeverityWarning, State: StateOpen},
		{Layer: "two", Severity: SeverityBlocking, State: StateOpen},
	}
	if BlocksLayer(issues, "one") {
		t.Fatal("warning should not block layer")
	}
	if BlocksLayer(issues, "two") != true {
		t.Fatal("open blocking issue should block layer")
	}
	issues[1].State = StateResolved
	if BlocksLayer(issues, "two") {
		t.Fatal("resolved issue should not block layer")
	}
	issues[1].State = StateRecheck
	if !BlocksLayer(issues, "two") {
		t.Fatal("issue requiring recheck should block layer")
	}
}
