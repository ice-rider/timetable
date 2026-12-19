package generation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
)

func syntheticSemesterFixture(tb testing.TB, groups int) (*engine.Problem, engine.SemesterConfig) {
	tb.Helper()
	input := engine.Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []engine.Building{{ID: 1, Name: "Campus A"}, {ID: 2, Name: "Campus B"}},
	}
	for i := 1; i <= 8; i++ {
		input.Disciplines = append(input.Disciplines, engine.Discipline{ID: domain.DisciplineID(i), Name: fmt.Sprintf("Discipline %d", i)})
	}
	for i := 1; i <= max(groups/2, 8); i++ {
		input.Teachers = append(input.Teachers, engine.TeacherInput{ID: domain.TeacherID(i), Name: fmt.Sprintf("Teacher %d", i)})
	}
	for i := 1; i <= max(groups/4, 4); i++ {
		input.Rooms = append(input.Rooms, engine.RoomInput{
			ID: domain.RoomID(i), Name: fmt.Sprintf("Room %d", i), Building: domain.BuildingID(i%2 + 1), Type: "seminar", Capacity: 32,
		})
	}
	for i := 0; i < groups; i++ {
		group := domain.GroupID(i + 1)
		input.Groups = append(input.Groups, engine.Group{ID: group, Name: fmt.Sprintf("Group %d", group), Size: 20, Course: i%4 + 1, StudyForm: "B", CalendarKey: "synthetic"})
		for j := 0; j < len(input.Disciplines); j++ {
			id := int64(len(input.Lessons) + 1)
			input.Lessons = append(input.Lessons, engine.LessonInput{
				ID: domain.LessonID(id), Item: id, Sequence: 1,
				Discipline: input.Disciplines[j].ID, Kind: "seminar", RoomType: "seminar",
				Teacher: input.Teachers[(i+j*3)%len(input.Teachers)].ID, Audience: domain.Audience{domain.WholeGroup(group)},
				SemesterHours: 16 + 16*(j%2), Biweekly: j%2 == 0,
			})
		}
	}
	p, err := engine.NewProblem(input)
	if err != nil {
		tb.Fatal(err)
	}
	first, err := time.Parse(time.DateOnly, "2027-02-01")
	if err != nil {
		tb.Fatal(err)
	}
	cal := calendar.GroupCalendar{
		Key: "synthetic", StartDate: first.Format(time.DateOnly), EndDate: first.AddDate(0, 0, 111).Format(time.DateOnly),
		FirstCycle: "A", Confirmed: true, WeekStarts: map[int]string{},
	}
	for w := 1; w <= 16; w++ {
		cal.Weeks = append(cal.Weeks, w)
		cal.WeekStarts[w] = first.AddDate(0, 0, 7*(w-1)).Format(time.DateOnly)
	}
	return p, engine.SemesterConfig{Weeks: cal.Weeks, FirstCycle: "A", GroupCalendars: map[string]calendar.GroupCalendar{cal.Key: cal}}
}

func BenchmarkSyntheticSemesterPhases(b *testing.B) {
	for _, groups := range []int{12, 96} {
		b.Run(fmt.Sprintf("%d-groups", groups), func(b *testing.B) {
			p, cfg := syntheticSemesterFixture(b, groups)
			b.Run("compile", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := compiler.Compile(b.Context(), p, cfg); err != nil {
						b.Fatal(err)
					}
				}
			})
			opt := Options{Budget: 10 * time.Second, MaxSteps: 32, Parallelism: 1, Seed: 77}
			b.Run("solve", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					s, err := solveSemester(b.Context(), p, cfg, opt, nil)
					if err != nil {
						b.Fatal(err)
					}
					b.ReportMetric(float64(s.Result.Steps), "last-steps")
					b.ReportMetric(float64(s.Result.MissingHours), "last-missing-hours")
					b.ReportMetric(float64(s.Result.HardViolations), "last-conflicts")
					b.ReportMetric(s.Result.SoftPenalty, "last-penalty")
				}
			})
			b.Run("full-hard-check", func(b *testing.B) {
				s, err := solveSemester(b.Context(), p, cfg, opt, nil)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					_ = hard.Check(s.Schedule, nil)
				}
			})
		})
	}
}

// Use a single worker, fixed seed and step budget to compare semantic output
// before and after performance-only changes. Preview timing is not compared.
func TestSyntheticSemesterFixedSteps(t *testing.T) {
	for _, groups := range []int{12, 96} {
		t.Run(fmt.Sprintf("%d-groups", groups), func(t *testing.T) {
			p, cfg := syntheticSemesterFixture(t, groups)
			opt := Options{Budget: 10 * time.Second, MaxSteps: 32, Parallelism: 1, Seed: 77}
			var want [sha256.Size]byte
			for i := 0; i < 2; i++ {
				s, err := solveSemester(t.Context(), p, cfg, opt, nil)
				if err != nil {
					t.Fatal(err)
				}
				violations := hard.ConflictCount(hard.Check(s.Schedule, nil))
				missing, _ := hard.MissingSemesterHours(s.Schedule)
				if violations != 0 || missing != 0 || s.Result.HardViolations != violations || s.Result.MissingHours != missing {
					t.Fatalf("solver/recheck conflicts=%d/%d missing=%d/%d", s.Result.HardViolations, violations, s.Result.MissingHours, missing)
				}
				data, err := json.Marshal(s.Schedule.Assignments())
				if err != nil {
					t.Fatal(err)
				}
				got := sha256.Sum256(data)
				if i == 0 {
					want = got
				} else if got != want {
					t.Fatalf("single-worker fixed-step output changed: got %x want %x", got, want)
				}
				t.Logf("assignments=%x conflicts=%d missing=%d penalty=%.2f steps=%d", got, violations, missing, s.Result.SoftPenalty, s.Result.Steps)
			}
		})
	}
}

// TestSyntheticSemesterScaling is an opt-in experimental runner, not a
// wall-clock CI assertion. Select a single requested width per process so
// peak RSS can be attributed to that width by the caller.
func TestSyntheticSemesterScaling(t *testing.T) {
	raw := os.Getenv("TIMETABLE_PERF_WORKERS")
	if raw == "" {
		t.Skip("set TIMETABLE_PERF_WORKERS to run the synthetic scaling experiment")
	}
	workers, err := strconv.Atoi(raw)
	if err != nil || (workers != 1 && workers != 2 && workers != 4 && workers != 8 && workers != 16) {
		t.Fatal("TIMETABLE_PERF_WORKERS must be one of 1, 2, 4, 8, 16")
	}
	budget := time.Second
	if raw := os.Getenv("TIMETABLE_PERF_BUDGET"); raw != "" {
		budget, err = time.ParseDuration(raw)
		if err != nil || budget <= 0 {
			t.Fatal("TIMETABLE_PERF_BUDGET must be a positive Go duration")
		}
	}
	groups := 12
	if raw := os.Getenv("TIMETABLE_PERF_GROUPS"); raw != "" {
		groups, err = strconv.Atoi(raw)
		if err != nil || (groups != 12 && groups != 96) {
			t.Fatal("TIMETABLE_PERF_GROUPS must be 12 or 96")
		}
	}
	concurrent := 1
	if raw := os.Getenv("TIMETABLE_PERF_JOBS"); raw != "" {
		concurrent, err = strconv.Atoi(raw)
		if err != nil || concurrent < 1 || concurrent > 2 {
			t.Fatal("TIMETABLE_PERF_JOBS must be 1 or 2")
		}
	}
	opt := Options{Parallelism: workers, Budget: budget, experimentalWideSemester: os.Getenv("TIMETABLE_PERF_WIDE") == "1"}
	effective := resolveSemesterParallelism(opt)
	if opt.experimentalWideSemester && effective != workers {
		t.Fatalf("cannot run actual width %d: effective=%d (GOMAXPROCS=%d, visible CPU=%d)", workers, effective, runtime.GOMAXPROCS(0), runtime.NumCPU())
	}
	p, cfg := syntheticSemesterFixture(t, groups)
	t.Logf("groups=%d requested_workers=%d effective_workers=%d concurrent_jobs=%d gomaxprocs=%d visible_cpus=%d search_budget=%s",
		groups, workers, effective, concurrent, runtime.GOMAXPROCS(0), runtime.NumCPU(), budget)
	for _, seed := range []uint64{77, 77, 197, 197} {
		var jobs sync.WaitGroup
		for i := 0; i < concurrent; i++ {
			jobs.Go(func() {
				started := time.Now()
				var points []string
				var preparation, firstComplete time.Duration
				run := opt
				run.Seed = seed
				s, err := solveSemester(t.Context(), p, cfg, run, func(v Progress) {
					if v.Preview == nil {
						preparation = time.Since(started)
						return
					}
					elapsed := time.Since(started)
					if v.HardViolations == 0 && v.Placed == v.Lessons && firstComplete == 0 {
						firstComplete = elapsed
					}
					points = append(points, fmt.Sprintf("%s:%d/%d/%d/%.2f", elapsed.Truncate(time.Millisecond), v.Placed, v.Lessons, v.HardViolations, v.SoftPenalty))
				})
				if err != nil {
					t.Errorf("seed %d job %d: %v", seed, i, err)
					return
				}
				first := "not-observed"
				if firstComplete > 0 {
					first = firstComplete.Round(time.Millisecond).String()
				}
				t.Logf("seed=%d job=%d preparation=%s wall=%s first_complete_preview=%s missing_hours=%d conflicts=%d penalty=%.2f steps=%d previews=[%v]",
					seed, i, preparation.Round(time.Millisecond), time.Since(started).Round(time.Millisecond), first,
					s.Result.MissingHours, s.Result.HardViolations, s.Result.SoftPenalty, s.Result.Steps, points)
			})
		}
		jobs.Wait()
	}
}

// TestSyntheticSemesterStop records cancellation-to-return latency on a separate
// continuously-running job, leaving the equal-budget trials unaffected.
func TestSyntheticSemesterStop(t *testing.T) {
	raw := os.Getenv("TIMETABLE_PERF_WORKERS")
	if raw == "" {
		t.Skip("set TIMETABLE_PERF_WORKERS to measure cancellation")
	}
	workers, err := strconv.Atoi(raw)
	if err != nil || workers < 1 {
		t.Fatal("TIMETABLE_PERF_WORKERS must be positive")
	}
	p, cfg := syntheticSemesterFixture(t, 12)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var stopped time.Time
	opt := Options{Seed: 77, Parallelism: workers, UntilStopped: true, experimentalWideSemester: os.Getenv("TIMETABLE_PERF_WIDE") == "1"}
	s, err := solveSemester(ctx, p, cfg, opt, func(v Progress) {
		if v.Preview != nil && stopped.IsZero() {
			stopped = time.Now()
			cancel()
		}
	})
	if err != nil || stopped.IsZero() || !s.Result.Cancelled {
		t.Fatalf("continuous search did not return after cancel (cancel requested=%t): %v", !stopped.IsZero(), err)
	}
	t.Logf("requested_workers=%d effective_workers=%d stop_to_return=%s missing_hours=%d conflicts=%d",
		workers, resolveSemesterParallelism(opt), time.Since(stopped), s.Result.MissingHours, s.Result.HardViolations)
}
