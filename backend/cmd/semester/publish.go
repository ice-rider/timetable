package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// publish prepares an isolated preview candidate and publishes only a validated
// pointer in the local result file. It never rewrites the current preview
// database or silently switches a running application to a new one.
func publish(ctx context.Context, args []string) (err error) {
	flags := flag.NewFlagSet("semester publish", flag.ContinueOnError)
	input := flags.String("input", "", "prepared private directory")
	dsn := flags.String("database-url", "", "local timetable_preview database used as the connection anchor")
	budget := flags.Duration("budget", 5*time.Minute, "search budget")
	workers := flags.Int("workers", 16, "parallel workers")
	if err := flags.Parse(args); err != nil {
		return err
	}
	u, parseErr := localPreviewURL(*dsn)
	if *input == "" || parseErr != nil || *budget <= 0 || *workers < 1 {
		return errors.New("provide -input, local PostgreSQL -database-url ending in /timetable_preview, positive -budget and -workers")
	}
	var findings []finding
	if err := decodeLocal(filepath.Join(*input, "reconciliation.json"), &findings); err != nil || len(findings) != 0 {
		return errors.New("source reconciliation has unresolved findings")
	}
	var portable seed.PortableDataset
	var cal engine.SemesterConfig
	if err := decodeLocal(filepath.Join(*input, "dataset.json"), &portable); err != nil {
		return err
	}
	if err := decodeLocal(filepath.Join(*input, "calendar.json"), &cal); err != nil {
		return err
	}
	data, err := portable.ToDataset()
	if err != nil {
		return err
	}
	st, name, cleanup, err := previewCandidateDB(ctx, u)
	if err != nil {
		return err
	}
	keepCandidate := false
	defer func() {
		if cleanErr := cleanup(keepCandidate); cleanErr != nil {
			err = errors.Join(err, cleanErr)
		}
	}()
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate isolated preview candidate: %w", err)
	}
	if _, err := seed.Load(ctx, st, data); err != nil {
		return fmt.Errorf("load isolated preview candidate: %w", err)
	}
	p, err := st.LoadProblem(ctx)
	if err != nil {
		return err
	}
	compiled, err := compiler.Compile(ctx, p, cal)
	if err != nil {
		return fmt.Errorf("preview candidate failed preflight: %w", err)
	}
	if report := semesterPreflightReport(compiled, p); report.Status != "passed" {
		return fmt.Errorf("preview candidate blocked: %s", strings.Join(report.Blocking, ", "))
	}
	result, err := generation.New(st).Generate(ctx, store.Actor{Type: db.ActorTypeSolver, ID: "semester-preview"}, generation.Options{
		Semester: &cal,
		Name:     "Проверенный кандидат для предпросмотра", Budget: *budget, Parallelism: *workers, Seed: 1,
	}, nil)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if result.SurplusHours != 0 {
		return fmt.Errorf("preview candidate has %d unapproved surplus academic hours; previous preview unchanged", result.SurplusHours)
	}
	if result.Cancelled || !result.Ready || result.MissingHours != 0 || result.HardViolations != 0 {
		return fmt.Errorf("preview candidate is not ready (missing hours: %d, hard conflicts: %d); previous preview unchanged", result.MissingHours, result.HardViolations)
	}
	_, persisted, _, err := st.ReadSchedule(ctx, result.ScheduleID)
	if err != nil {
		return fmt.Errorf("reopen isolated candidate for validation: %w", err)
	}
	missing, surplus, _ := hard.SemesterWorkloadCoverage(persisted)
	if persisted.Semester == nil || missing != 0 || surplus != 0 || !persisted.Semester.CalendarsConfirmed(persisted.P) ||
		persisted.Semester.ReviewRequired || len(hard.OutstandingLessonIDs(persisted)) != 0 {
		return errors.New("saved candidate did not pass calendar and coverage validation; previous preview unchanged")
	}
	if issues, _ := hard.Split(hard.Check(persisted, nil)); len(issues) != 0 {
		return errors.New("saved candidate has hard violations; previous preview unchanged")
	}
	if err := saveLocal(*input, "published-result.json", map[string]any{
		"database_name": name, "schedule_id": result.ScheduleID, "ready": true,
		"missing_hours": result.MissingHours, "hard_violations": result.HardViolations, "duration": result.Duration,
	}); err != nil {
		return err
	}
	keepCandidate = true
	fmt.Printf("verified schedule %d in candidate database %s; existing preview unchanged\n", result.ScheduleID, name)
	return nil
}

// localPreviewURL rejects connection parameters which can override the
// validated host, port or database (for example host, hostaddr or service).
func localPreviewURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		(u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") ||
		u.Path != "/timetable_preview" || u.Opaque != "" || u.Fragment != "" {
		return nil, errors.New("preview database must be local and named timetable_preview")
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("invalid preview connection options")
	}
	for key, opts := range values {
		if (key != "sslmode" && key != "connect_timeout") || len(opts) != 1 {
			return nil, errors.New("unsupported preview connection option")
		}
	}
	return u, nil
}

func previewCandidateDB(ctx context.Context, control *url.URL) (*store.Store, string, func(bool) error, error) {
	conn, err := pgx.Connect(ctx, control.String())
	if err != nil {
		return nil, "", nil, errors.New("cannot connect to the local timetable_preview database")
	}
	name := "tt_preview_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+identifier+" TEMPLATE template0"); err != nil {
		_ = conn.Close(ctx)
		return nil, "", nil, errors.New("cannot create an isolated preview candidate; local PostgreSQL role needs CREATEDB")
	}
	var st *store.Store
	cleanup := func(keep bool) (resultErr error) {
		if st != nil {
			st.Close()
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		defer func() {
			if err := conn.Close(cleanupCtx); err != nil {
				resultErr = errors.Join(resultErr, errors.New("could not close local preview connection"))
			}
		}()
		if !keep {
			if _, err := conn.Exec(cleanupCtx, "DROP DATABASE "+identifier+" WITH (FORCE)"); err != nil {
				return fmt.Errorf("could not clean up isolated candidate %s", name)
			}
		}
		return nil
	}
	candidate := *control
	candidate.Path = "/" + name
	st, err = store.Open(ctx, candidate.String())
	if err != nil {
		return nil, "", nil, errors.Join(errors.New("cannot open the isolated preview candidate"), cleanup(false))
	}
	return st, name, cleanup, nil
}
