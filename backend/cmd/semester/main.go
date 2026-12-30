// Command semester reconciles local semester inputs and runs isolated database acceptance.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func main() { os.Exit(commandExitCode()) }

func commandExitCode() int {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: semester prepare|verify|publish")
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var err error
	switch os.Args[1] {
	case "prepare":
		err = prepare(os.Args[2:])
	case "verify":
		err = verify(ctx, os.Args[2:])
	case "publish":
		err = publish(ctx, os.Args[2:])
	default:
		err = errors.New("expected prepare or verify")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func decodeLocal(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	decodeErr := decoder.Decode(value)
	return errors.Join(decodeErr, f.Close())
}

func saveLocal(dir, name string, value any) (resultErr error) {
	f, err := os.CreateTemp(dir, ".semester-*")
	if err != nil {
		return err
	}
	defer func() {
		// A successful rename transfers the file; only an unsuccessful write leaves a temporary file.
		if resultErr != nil {
			if err := os.Remove(f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary semester file: %w", err))
			}
		}
	}()
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func verify(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("semester verify", flag.ContinueOnError)
	input := flags.String("input", "", "prepared private directory")
	budget := flags.Duration("budget", time.Minute, "generation budget per worker count")
	workers := flags.Int("workers", 1, "worker count for this isolated process")
	preflight := flags.Bool("preflight", false, "validate the imported dataset and calendar without generating")
	compareVUC := flags.Bool("compare-vuc", false, "compare Monday and Thursday for VUC with identical seed and budget")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *input == "" || *workers < 1 || *budget <= 0 {
		return errors.New("provide -input, a positive -workers and a positive -budget")
	}
	var findings []finding
	if err := decodeLocal(filepath.Join(*input, "reconciliation.json"), &findings); err != nil || len(findings) != 0 {
		return errors.New("the source reconciliation report is missing or has unresolved findings")
	}
	var portable seed.PortableDataset
	var calendar engine.SemesterConfig
	if err := decodeLocal(filepath.Join(*input, "dataset.json"), &portable); err != nil {
		return errors.New("cannot read the prepared dataset")
	}
	if err := decodeLocal(filepath.Join(*input, "calendar.json"), &calendar); err != nil {
		return errors.New("cannot read the reviewed calendar")
	}
	data, err := portable.ToDataset()
	if err != nil {
		_ = saveLocal(*input, "preflight.json", map[string]string{"error": err.Error()})
		return errors.New("dataset validation failed; see the local preflight report")
	}
	// A new throwaway database is allocated per invocation. See acceptance.go.
	st, cleanup, err := acceptanceDB(ctx)
	if err != nil {
		return err
	}
	defer cleanup()
	if _, err := seed.Load(ctx, st, data); err != nil {
		_ = saveLocal(*input, "preflight.json", map[string]string{"error": err.Error()})
		return errors.New("dataset could not be loaded; see the local preflight report")
	}
	p, err := st.LoadProblem(ctx)
	var compiled *compiler.CompiledProblem
	if err == nil {
		compiled, err = compiler.Compile(ctx, p, calendar)
	}
	if err != nil {
		_ = saveLocal(*input, "preflight.json", map[string]string{"error": err.Error()})
		return errors.New("semester preflight failed; see the local preflight report")
	}
	if *preflight {
		report := semesterPreflightReport(compiled, p)
		if err := saveLocal(*input, "preflight.json", report); err != nil {
			return err
		}
		if report.Status != "passed" {
			return errors.New("semester preflight cannot approve this input; see the local preflight report")
		}
		return nil
	}
	if *compareVUC {
		comparison, err := generation.CompareVUCDays(ctx, p, calendar, generation.Options{
			Name: "Сравнение ВУЦ", Budget: *budget, Parallelism: *workers, Seed: 1,
		})
		if err != nil {
			_ = saveLocal(*input, "vuc-day-comparison.json", map[string]string{"error": err.Error()})
			return errors.New("VUC day comparison failed; see the local report")
		}
		if err := saveLocal(*input, "vuc-day-comparison.json", comparison); err != nil {
			return err
		}
		if comparison.Selected == "" {
			return errors.New("neither VUC day produced a complete schedule; see the local comparison report")
		}
		calendar.VUCDay = comparison.Selected
		return saveLocal(*input, "calendar.json", calendar)
	}
	result, err := generation.New(st).Generate(ctx, store.Actor{Type: db.ActorTypeSolver, ID: "semester-acceptance"}, generation.Options{
		Semester: &calendar,
		Name:     "Приёмка", Budget: *budget, Parallelism: *workers, Seed: 1,
	}, nil)
	if err != nil {
		_ = saveLocal(*input, "preflight.json", map[string]string{"error": err.Error()})
		return errors.New("semester generation failed; see the local preflight report")
	}
	metrics := map[string]any{
		"workers": *workers, "ready": result.Ready && result.SurplusHours == 0, "missing_hours": result.MissingHours,
		"surplus_hours": result.SurplusHours, "course_terms": result.CourseTerms,
		"calendars_confirmed": result.CalendarsConfirmed, "warnings": result.Warnings,
		"hard_violations": result.HardViolations, "missing_reason_counts": result.MissingReasonCounts, "saturday_pairs": result.SaturdayPairs, "optional_saturday_pairs": result.OptionalSaturdayPairs,
		"duration": result.Duration, "peak_rss_kib": peakRSS(), "soft_penalty": result.SoftPenalty,
	}
	if err := saveLocal(*input, fmt.Sprintf("result-%d.json", *workers), metrics); err != nil {
		return err
	}
	if !result.Ready || result.SurplusHours > 0 {
		return errors.New("semester verification did not produce an approvable schedule; see the local result report")
	}
	return nil
}

type preflightReport struct {
	Status             string   `json:"status"`
	Blocking           []string `json:"blocking,omitempty"`
	Warnings           []string `json:"warnings,omitempty"`
	EmptyDomains       []int64  `json:"empty_domains,omitempty"`
	CalendarsConfirmed bool     `json:"calendars_confirmed"`
}

func semesterPreflightReport(compiled *compiler.CompiledProblem, problem *engine.Problem) preflightReport {
	semester := compiled.Semester
	report := preflightReport{Status: "passed", CalendarsConfirmed: semester.CalendarsConfirmed(problem), Warnings: semester.Warnings}
	if !report.CalendarsConfirmed {
		report.Blocking = append(report.Blocking, "unconfirmed_calendar")
	}
	if semester.ReviewRequired {
		report.Blocking = append(report.Blocking, "semester_review_required")
	}
	if len(compiled.EmptyDomains) != 0 {
		report.Blocking = append(report.Blocking, "empty_domains")
		for _, id := range compiled.EmptyDomains {
			report.EmptyDomains = append(report.EmptyDomains, int64(id))
		}
	}
	if len(report.Blocking) != 0 {
		report.Status = "blocked"
	}
	return report
}
