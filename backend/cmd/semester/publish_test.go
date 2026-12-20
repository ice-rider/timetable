package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func TestLocalPreviewURLRejectsRoutingOverrides(t *testing.T) {
	for _, raw := range []string{
		"postgres://example.org/timetable_preview",
		"postgres://127.0.0.1/production",
		"postgres://127.0.0.1/timetable_preview?host=example.org",
		"postgres://localhost/timetable_preview?%64bname=production",
		"postgres://127.0.0.1/timetable_preview?service=other",
		"postgres://127.0.0.1/timetable_preview?sslmode=disable&sslmode=require",
	} {
		if _, err := localPreviewURL(raw); err == nil {
			t.Errorf("accepted unexpected preview routing: %s", raw)
		}
	}
	if _, err := localPreviewURL("postgres://127.0.0.1:5432/timetable_preview?sslmode=disable"); err != nil {
		t.Fatal(err)
	}
}

func TestPublishNeverReplacesPreviousPreviewOnFailure(t *testing.T) {
	base, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil || base.Scheme == "" || (base.Hostname() != "127.0.0.1" && base.Hostname() != "localhost" && base.Hostname() != "::1") {
		t.Skip("requires local PostgreSQL TEST_DATABASE_URL")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	var existed bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_database WHERE datname='timetable_preview')").Scan(&existed); err != nil {
		t.Fatal(err)
	}
	if existed {
		t.Skip("never use a preexisting preview database in a test")
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE timetable_preview TEMPLATE template0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, "DROP DATABASE timetable_preview WITH (FORCE)")
	})
	base.Path = "/timetable_preview"
	control, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close(context.Background()) })
	if _, err := control.Exec(ctx, "CREATE TABLE preview_guard(value text NOT NULL); INSERT INTO preview_guard VALUES('original')"); err != nil {
		t.Fatal(err)
	}

	// A fully isolated database; no external source records or identifiers.
	input := t.TempDir()
	marker := filepath.Join(input, "published-result.json")
	const before = "{\"database_name\":\"timetable_preview\",\"schedule_id\":17,\"ready\":true}\n"
	if err := os.WriteFile(marker, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	countCandidates := func() int {
		t.Helper()
		var count int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM pg_database WHERE starts_with(datname, 'tt_preview_')").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	initialCandidates := countCandidates()
	assertPriorPreview := func() {
		t.Helper()
		value, err := os.ReadFile(marker)
		if err != nil || string(value) != before {
			t.Fatalf("failed publish changed the original file: %q, %v", value, err)
		}
		var preserved string
		if err := control.QueryRow(ctx, "SELECT value FROM preview_guard").Scan(&preserved); err != nil || preserved != "original" {
			t.Fatalf("failed publish changed prior preview DB: %q / %v", preserved, err)
		}
		if count := countCandidates(); count != initialCandidates {
			t.Fatalf("failed publish left an unvalidated database: %d != %d", count, initialCandidates)
		}
	}
	args := []string{"-input", input, "-database-url", base.String(), "-budget", "100ms", "-workers", "1"}
	if err := publish(ctx, args); err == nil {
		t.Fatal("publish accepted absent reconciliation report")
	}
	assertPriorPreview()

	data := seed.PortableDataset{
		Format: seed.PortableFormat, Version: seed.PortableVersion, Name: "Preview test",
		ExactWeeks: true, SemesterWeeks: 1, TimeGrid: seed.PortableTimeGrid{Days: 2, PeriodsPerDay: 1},
		Periods:     []seed.PortablePeriod{{Number: 1, Start: "08:30", End: "10:00"}},
		Teachers:    []seed.PortableTeacher{{Key: "t", FullName: "Synthetic Teacher"}},
		Disciplines: []seed.PortableDiscipline{{Key: "one", Name: "First"}, {Key: "two", Name: "Second"}},
		Groups:      []seed.PortableGroup{{Key: "g", Size: 10, CalendarKey: "spring"}},
	}
	for _, d := range data.Disciplines {
		data.CurriculumItems = append(data.CurriculumItems, seed.PortableCurriculumItem{
			Discipline: d.Key, Kind: db.LessonKindLecture, Teacher: "t", SemesterHours: 2, LocationKind: "online",
			Audience: []seed.PortableAudience{{Group: "g"}},
		})
	}
	cfg := engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A",
		GroupCalendars: map[string]calendar.GroupCalendar{
			"spring": {Key: "spring", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1},
				WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A", Confirmed: true},
		},
		Rules: []engine.SlotRule{{Days: []string{"MO"}, Periods: []uint8{1}, Allow: true}},
	}
	for file, value := range map[string]any{"dataset.json": data, "calendar.json": cfg, "reconciliation.json": []finding{}} {
		if err := saveLocal(input, file, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := publish(ctx, args); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("expected generation to detect missing coverage: %v", err)
	}
	assertPriorPreview()

	data.CurriculumItems = data.CurriculumItems[:1]
	if err := saveLocal(input, "dataset.json", data); err != nil {
		t.Fatal(err)
	}
	if err := publish(ctx, args); err != nil {
		t.Fatal(err)
	}
	var result struct {
		DatabaseName   string `json:"database_name"`
		ScheduleID     int64  `json:"schedule_id"`
		Ready          bool   `json:"ready"`
		MissingHours   int    `json:"missing_hours"`
		HardViolations int    `json:"hard_violations"`
		Duration       string `json:"duration"`
	}
	if err := decodeLocal(marker, &result); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(result.DatabaseName, "tt_preview_") || result.DatabaseName == "timetable_preview" {
		t.Fatalf("invalid fresh candidate reference: %q", result.DatabaseName)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", pgx.Identifier{result.DatabaseName}.Sanitize()))
	})
	if !result.Ready || result.ScheduleID == 0 || countCandidates() != initialCandidates+1 {
		t.Fatalf("valid candidate not retained: %+v", result)
	}
	var preserved string
	if err := control.QueryRow(ctx, "SELECT value FROM preview_guard").Scan(&preserved); err != nil || preserved != "original" {
		t.Fatalf("successful candidate creation changed control DB: %q / %v", preserved, err)
	}
}
