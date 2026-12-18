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

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: semester prepare|verify|publish")
		os.Exit(2)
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
		os.Exit(1)
	}
}

func decodeLocal(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func saveLocal(dir, name string, value any) error {
	f, err := os.CreateTemp(dir, ".semester-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		f.Close()
		return err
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
		status := "passed"
		if len(compiled.EmptyDomains) > 0 {
			status = "empty_domains"
		}
		if err := saveLocal(*input, "preflight.json", map[string]any{"status": status, "empty_domains": compiled.EmptyDomains}); err != nil {
			return err
		}
		if status != "passed" {
			return errors.New("some lessons have no legal candidate; see the local preflight report")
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
		"workers": *workers, "ready": result.Ready, "missing_hours": result.MissingHours,
		"hard_violations": result.HardViolations, "missing_reason_counts": result.MissingReasonCounts, "saturday_pairs": result.SaturdayPairs, "optional_saturday_pairs": result.OptionalSaturdayPairs,
		"duration": result.Duration, "peak_rss_kib": peakRSS(), "soft_penalty": result.SoftPenalty,
	}
	if err := saveLocal(*input, fmt.Sprintf("result-%d.json", *workers), metrics); err != nil {
		return err
	}
	if !result.Ready {
		return errors.New("semester verification did not produce an approvable schedule; see the local result report")
	}
	return nil
}
