package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestCandidateConfigOnlyAcceptsDedicatedNumericLoopbackDatabase(t *testing.T) {
	valid := "postgres://auditor:test@127.0.0.1:55432/tt_audit_fixture?sslmode=disable"
	cfg, err := candidateConfig(valid)
	if err != nil || cfg.RuntimeParams["default_transaction_read_only"] != "on" {
		t.Fatalf("local fixture config is not read-only: %v", err)
	}
	for _, dsn := range []string{
		"postgres://auditor:test@127.0.0.1:55432/timetable",
		"postgres://auditor:test@localhost:55432/tt_audit_fixture",
		"postgres://auditor:test@192.0.2.1:55432/tt_audit_fixture",
		"postgres://auditor:test@127.0.0.1:55432/tt_audit_fixture?host=192.0.2.1",
		"postgres://auditor:test@127.0.0.1:55432/tt_audit_fixture?dbname=other",
		"postgres://auditor:test@127.0.0.1:55432/other/tt_audit_fixture",
	} {
		if _, err := candidateConfig(dsn); err == nil {
			t.Fatalf("unsafe candidate URL accepted: %s", dsn)
		}
	}
}

func TestSourceEvidenceCannotHideLostRowsOrLeakUnknownKeys(t *testing.T) {
	sources := map[string]sourceEvidence{}
	for _, role := range requiredSources {
		sources[role] = sourceEvidence{Total: 7, Imported: 5, Excluded: 2, Reviewed: true}
	}
	sources["workload"] = sourceEvidence{Total: 7, Imported: 5, Excluded: 1, Reviewed: true}
	sources["secret-school-label"] = sourceEvidence{Total: 42, Imported: 42, Reviewed: true}
	r := report{}
	r.inspectSources(sources)
	for _, want := range []string{"unreconciled_source:workload", "unknown_source_evidence_role"} {
		if !slices.Contains(r.Blocking, want) {
			t.Fatalf("missing blocker %q; got %v", want, r.Blocking)
		}
	}
	target := filepath.Join(t.TempDir(), "redacted.json")
	if err := saveReport(target, r); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(target)
	if err != nil || bytes.Contains(raw, []byte("secret-school-label")) {
		t.Fatalf("redacted report missing or unsafe: %v", err)
	}
	if err := saveReport(target, report{Ready: true}); err == nil {
		t.Fatal("prior report was overwritten")
	}
}

func TestMeasureHoursReportsDeficitAndSurplusWithoutNetting(t *testing.T) {
	p, err := engine.NewProblem(engine.Input{
		Grid:        domain.Grid{Days: 2, PeriodsPerDay: 2},
		Teachers:    []engine.TeacherInput{{ID: 1}},
		Groups:      []engine.Group{{ID: 1, Size: 1}},
		Disciplines: []engine.Discipline{{ID: 1}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Teacher: 1, Discipline: 1, Kind: "lecture", SemesterHours: 2,
				Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.Online},
			{ID: 2, Item: 2, Teacher: 1, Discipline: 1, Kind: "lecture", SemesterHours: 4,
				Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.Online},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = &engine.Semester{Mask: 3, Plans: []engine.LessonPlan{{Duration: 1}, {Duration: 1}}}
	for i, weeks := range []uint64{3, 1} {
		a := engine.Assignment{
			Placed: true, Slot: domain.Slot{Day: domain.Tuesday, Period: uint8(i + 1), Parity: domain.EveryWeek},
			Room: engine.None, Duration: 1, Weeks: weeks,
		}
		if err := s.Set(int32(i), a); err != nil {
			t.Fatal(err)
		}
	}
	var out layerReport
	measureHours(s, &out)
	if out.RequiredHours != 6 || out.ActualHours != 6 || out.MissingHours != 2 || out.SurplusHours != 2 {
		t.Fatalf("equal totals concealed workload errors: %+v", out)
	}
}
