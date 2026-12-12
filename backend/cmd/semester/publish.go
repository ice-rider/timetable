package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// publish saves a reviewed local run in an isolated, persistent preview database.
// It refuses the normal application database because loading the dataset replaces schedules.
func publish(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("semester publish", flag.ContinueOnError)
	input := flags.String("input", "", "prepared private directory")
	dsn := flags.String("database-url", "", "local timetable_preview database")
	budget := flags.Duration("budget", 5*time.Minute, "search budget")
	workers := flags.Int("workers", 16, "parallel workers")
	if err := flags.Parse(args); err != nil {
		return err
	}
	u, err := url.Parse(*dsn)
	if *input == "" || err != nil || u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" || u.Path != "/timetable_preview" || *budget <= 0 || *workers < 1 {
		return errors.New("provide -input, local -database-url ending in /timetable_preview, positive -budget and -workers")
	}
	var findings []finding
	if err := decodeLocal(filepath.Join(*input, "reconciliation.json"), &findings); err != nil || len(findings) != 0 {
		return errors.New("source reconciliation has unresolved findings")
	}
	var portable seed.PortableDataset
	var calendar engine.SemesterConfig
	if err := decodeLocal(filepath.Join(*input, "dataset.json"), &portable); err != nil {
		return err
	}
	if err := decodeLocal(filepath.Join(*input, "calendar.json"), &calendar); err != nil {
		return err
	}
	data, err := portable.ToDataset()
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	if _, err := seed.Load(ctx, st, data); err != nil {
		return err
	}
	p, err := st.LoadProblem(ctx)
	if err != nil {
		return err
	}
	if _, err := engine.BuildSemester(p, calendar); err != nil {
		return err
	}
	// Generation reads this reviewed calendar only in this process. The saved schedule
	// carries its snapshot, so the web API can read it without the private file.
	if err := os.Setenv("TIMETABLE_SEMESTER_CONFIG", filepath.Join(*input, "calendar.json")); err != nil {
		return err
	}
	result, err := generation.New(st).Generate(ctx, store.Actor{Type: db.ActorTypeSolver, ID: "semester-preview"}, generation.Options{
		Name: "Рабочий прогон · ограничения ОФП и советов", Budget: *budget, Parallelism: *workers, Seed: 1,
	}, nil)
	if err != nil {
		return err
	}
	if err := saveLocal(*input, "published-result.json", map[string]any{"schedule_id": result.ScheduleID, "ready": result.Ready, "missing_hours": result.MissingHours, "hard_violations": result.HardViolations, "duration": result.Duration}); err != nil {
		return err
	}
	fmt.Printf("saved preview schedule %d; ready=%t missing_hours=%d hard_violations=%d\n", result.ScheduleID, result.Ready, result.MissingHours, result.HardViolations)
	return nil
}
