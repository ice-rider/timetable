package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
)

func TestSemesterPreflightSeparatesBlockersFromWarnings(t *testing.T) {
	problem := &engine.Problem{Groups: []engine.Group{{CalendarKey: "test"}}}
	cal := calendar.GroupCalendar{Key: "test", StartDate: "2027-02-01", EndDate: "2027-02-07",
		Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A", Confirmed: true}
	semester := &engine.Semester{Config: engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A",
		GroupCalendars: map[string]calendar.GroupCalendar{"test": cal}}, Warnings: []string{"synthetic warning"}}
	compiled := &compiler.CompiledProblem{Semester: semester}
	if report := semesterPreflightReport(compiled, problem); report.Status != "passed" ||
		len(report.Blocking) != 0 || len(report.Warnings) != 1 || !report.CalendarsConfirmed {
		t.Fatalf("advisory warning must not block confirmation: %+v", report)
	}
	cal.Confirmed = false
	semester.Config.GroupCalendars["test"] = cal
	semester.ReviewRequired = true
	compiled.EmptyDomains = []domain.LessonID{42}
	report := semesterPreflightReport(compiled, problem)
	if report.Status != "blocked" || report.CalendarsConfirmed || !slices.Equal(report.EmptyDomains, []int64{42}) ||
		!slices.Equal(report.Blocking, []string{"unconfirmed_calendar", "semester_review_required", "empty_domains"}) {
		t.Fatalf("preflight failed to expose all independent blockers: %+v", report)
	}
}

func TestSaveLocalRemovesFailedWriteAndKeepsPreviousFile(t *testing.T) {
	dir := t.TempDir()
	const name = "report.json"
	if err := saveLocal(dir, name, "original"); err != nil {
		t.Fatal(err)
	}
	if err := saveLocal(dir, name, make(chan int)); err == nil {
		t.Fatal("unencodable report was accepted")
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(data) != "\"original\"\n" {
		t.Fatalf("previous report not preserved: %q, %v", data, err)
	}
	// A missing destination subdirectory also forces cleanup after a successful encode.
	if err := saveLocal(dir, filepath.Join("missing", name), "new"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected destination error, got %v", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != name {
		t.Fatalf("unexpected files: %v, %v", files, err)
	}
}
