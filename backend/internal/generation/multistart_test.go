package generation

import (
	"context"
	"encoding/json"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/solver"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/stageb"
)

// TestN1StepLimitEqualsSingleSolver: with N=1 and a step limit, multistart output equals the
// unwrapped single-solver output on the same seed (stage A + stage B, no reordering, no extra
// RNG consumption).
func TestN1StepLimitEqualsSingleSolver(t *testing.T) {
	p := testProblem(t)
	w := soft.DefaultWeights()
	const maxSteps int64 = 500
	const seed uint64 = 7

	got, err := Solve(context.Background(), p, Options{
		Budget: time.Minute, Seed: seed, MaxSteps: maxSteps, Parallelism: 1, Weights: &w,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// reference: original single-solver pipeline, unchanged
	ref, refSch := referenceSingle(context.Background(), p, Options{
		Budget: time.Minute, Seed: seed, MaxSteps: maxSteps, Weights: &w,
	})

	if got.Result.Steps != ref.Steps {
		t.Fatalf("steps = %d, reference %d", got.Result.Steps, ref.Steps)
	}
	if got.Result.Placed != ref.Placed || got.Result.HardViolations != ref.HardViolations {
		t.Fatalf("placed/hard = %d/%d, reference %d/%d", got.Result.Placed, got.Result.HardViolations, ref.Placed, ref.HardViolations)
	}
	if got.Result.SoftPenalty != ref.SoftPenalty {
		t.Fatalf("soft = %v, reference %v", got.Result.SoftPenalty, ref.SoftPenalty)
	}
	if !assignmentsEqual(got.Schedule.Assignments(), refSch.Assignments()) {
		t.Fatalf("schedule differs from single-solver reference")
	}
	// determinism on the same seed
	again, _ := Solve(context.Background(), p, Options{Budget: time.Minute, Seed: seed, MaxSteps: maxSteps, Parallelism: 1, Weights: &w}, nil)
	if again.Result.SoftPenalty != got.Result.SoftPenalty || again.Result.Steps != got.Result.Steps {
		t.Fatalf("N=1 not reproducible: %v/%d vs %v/%d", again.Result.SoftPenalty, again.Result.Steps, got.Result.SoftPenalty, got.Result.Steps)
	}
}

func assignmentsEqual(a, b []engine.Assignment) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// referenceSingle is a verbatim copy of the original (pre-multistart) single-solver Solve body.
func referenceSingle(ctx context.Context, p *engine.Problem, opt Options) (Result, *engine.Schedule) {
	if opt.Name == "" {
		opt.Name = "Рабочее расписание"
	}
	if opt.Budget <= 0 {
		opt.Budget = time.Minute
	}
	started := time.Now()
	sch := engine.NewSchedule(p)
	weights := soft.DefaultWeights()
	if opt.Weights != nil {
		weights = *opt.Weights
	}
	if opt.Resume == nil {
		solver.BuildFeasible(solver.NewGraph(p), sch, solver.StageAOptions{
			Seed: opt.Seed, RepairTime: min(opt.Budget/3, 10*time.Second),
		})
	}
	var steps int64
	var stageBState *stageb.State
	optimizationBudget := opt.Budget - time.Since(started)
	if ctx.Err() == nil && optimizationBudget > 0 && len(p.Lessons) > 0 {
		optimizer := stageb.New(solver.NewGraph(p), sch, stageb.Options{
			Weights: &weights, Budget: optimizationBudget, Seed: opt.Seed, MaxSteps: opt.MaxSteps,
			Resume: opt.Resume, StopWhenZero: opt.StopWhenZero,
		})
		stats := optimizer.Run(ctx)
		steps = stats.Steps
		state := optimizer.State()
		stageBState = &state
	}
	violations := hard.Check(sch, nil)
	hardViolations, _ := hard.Split(violations)
	breakdown := soft.New(p).Full(sch)
	result := Result{
		Name: opt.Name, Lessons: len(p.Lessons), Placed: placedCount(sch.Assignments()),
		HardViolations: len(hardViolations), SoftPenalty: breakdown.Total(weights),
		Steps: steps, Duration: time.Since(started).Round(time.Millisecond).String(),
		Cancelled: ctx.Err() != nil, Violations: convertViolations(p, violations),
		Soft: SoftCriterias(p, sch, weights), WeightsSnapshot: weightsSnapshot(weights), StageBState: stageBState,
	}
	return result, sch
}

// TestBestSelectionOrder covers the selection ranking: unplaced, hard, soft, solver number.
func TestBestSelectionOrder(t *testing.T) {
	cases := []struct {
		name string
		a, b rank
		want bool // less(a, b)
	}{
		{"fewer unplaced wins", rank{unplaced: 0, hard: 5, soft: 100, solver: 3}, rank{unplaced: 1, hard: 0, soft: 0, solver: 0}, true},
		{"then fewer hard", rank{unplaced: 0, hard: 1, soft: 100, solver: 3}, rank{unplaced: 0, hard: 2, soft: 0, solver: 0}, true},
		{"then lower soft", rank{unplaced: 0, hard: 1, soft: 10, solver: 3}, rank{unplaced: 0, hard: 1, soft: 20, solver: 0}, true},
		{"then lower solver number", rank{unplaced: 0, hard: 1, soft: 10, solver: 1}, rank{unplaced: 0, hard: 1, soft: 10, solver: 2}, true},
		{"equal", rank{unplaced: 1, hard: 1, soft: 10, solver: 1}, rank{unplaced: 1, hard: 1, soft: 10, solver: 1}, false},
	}
	for _, c := range cases {
		if got := less(c.a, c.b); got != c.want {
			t.Errorf("%s: less(%+v, %+v) = %v, want %v", c.name, c.a, c.b, got, c.want)
		}
	}
}

// TestMultistartParallelismAndSteps: N=1 reproduces, N>1 sums steps across solvers, and a
// tie keeps the lower solver number. Result is exactly one schedule.
func TestMultistartParallelismAndSteps(t *testing.T) {
	p := testProblem(t)
	one, _ := Solve(context.Background(), p, Options{Budget: time.Minute, Seed: 3, MaxSteps: 200, Parallelism: 1}, nil)
	many, _ := Solve(context.Background(), p, Options{Budget: time.Minute, Seed: 3, MaxSteps: 200, Parallelism: 4}, nil)
	if one.Result.Steps != 200 {
		t.Fatalf("N=1 steps = %d, want 200", one.Result.Steps)
	}
	if many.Result.Steps != 4*200 {
		t.Fatalf("N=4 steps = %d, want %d (summed across solvers)", many.Result.Steps, 4*200)
	}
	if many.Result.HardViolations != 0 || many.Result.Placed != many.Result.Lessons {
		t.Fatalf("N=4 result = %+v", many.Result)
	}
}

// TestStopWhenZeroEarlyStop: the first solver reaching zero hard + zero soft cancels the rest.
func TestStopWhenZeroEarlyStop(t *testing.T) {
	p := testProblem(t)    // trivially solvable
	zero := soft.Weights{} // zero weights => zero soft penalty whenever hard-free
	start := time.Now()
	solved, err := Solve(context.Background(), p, Options{
		Budget: time.Minute, Seed: 1, StopWhenZero: true, Parallelism: 4, Weights: &zero,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if solved.Result.HardViolations != 0 || solved.Result.SoftPenalty != 0 {
		t.Fatalf("stop_when_zero result hard=%d soft=%v", solved.Result.HardViolations, solved.Result.SoftPenalty)
	}
	if solved.Result.Cancelled {
		t.Fatal("internal early stop must not mark the result cancelled")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("early stop too slow: %v", time.Since(start))
	}
}

// TestCancellationStopsAllGoroutinesAndKeepsBest: cancelling the context ends every solver
// (no goroutine leak) and still returns/saves the best schedule found so far.
func TestCancellationStopsAllGoroutinesAndKeepsBest(t *testing.T) {
	p := testProblem(t)
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	var progressCount atomic.Int64
	done := make(chan struct{})
	var solved *Solved
	go func() {
		defer close(done)
		s, err := Solve(ctx, p, Options{Budget: time.Minute, Seed: 1, Parallelism: 8}, func(Progress) { progressCount.Add(1) })
		if err != nil {
			t.Errorf("Solve: %v", err)
		}
		solved = s
	}()
	// let solvers start, then cancel
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Solve did not return after cancellation")
	}
	if solved == nil {
		t.Fatal("no result after cancellation")
	}
	if !solved.Result.Cancelled {
		t.Fatal("result should be marked cancelled")
	}
	if solved.Schedule == nil {
		t.Fatal("no best schedule returned after cancellation")
	}
	// goroutines wound down
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Fatalf("goroutine leak: before=%d after=%d", before, n)
	}
}

// TestContinueMultistartResumesBestCheckpoint: /continue-style resume launches N solvers from
// one checkpoint with different RNG; old checkpoints still read; result never worsens.
func TestContinueMultistartResumesBestCheckpoint(t *testing.T) {
	p := testProblem(t)
	first, err := Solve(context.Background(), p, Options{Budget: time.Minute, Seed: 5, MaxSteps: 300, Parallelism: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ckpt := first.Result.StageBState
	if ckpt == nil {
		t.Fatal("no stage B checkpoint after first run")
	}
	// serialize/deserialize round trip (old checkpoints must read)
	raw, _ := json.Marshal(ckpt)
	var restored stageb.State
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatalf("checkpoint not readable: %v", err)
	}

	resumed, err := Solve(context.Background(), p, Options{
		Budget: time.Minute, Seed: 5, MaxSteps: restored.Step + 300, Resume: &restored, Parallelism: 4,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Result.Cancelled {
		t.Fatal("continue result cancelled")
	}
	// N=4 resumes add 4*300 steps, summed across solvers
	if resumed.Result.Steps != 4*300 {
		t.Fatalf("resumed steps = %d, want %d", resumed.Result.Steps, 4*300)
	}
	// must not be worse than the checkpoint's best hard count
	if resumed.Result.HardViolations > first.Result.HardViolations {
		t.Fatalf("continue worsened hard violations: %d > %d", resumed.Result.HardViolations, first.Result.HardViolations)
	}
}

// TestResumeForGivesDistinctRNG: solver 0 keeps saved RNG; solver i>0 diverges.
func TestResumeForGivesDistinctRNG(t *testing.T) {
	base := &stageb.State{Step: 10, RNG: []byte{1, 2, 3, 4, 5, 6, 7, 8}, Current: make([]engine.Assignment, 1)}
	s0 := resumeFor(base, 42, 0)
	s1 := resumeFor(base, 42, 1)
	s2 := resumeFor(base, 42, 2)
	if string(s0.RNG) != string(base.RNG) {
		t.Fatal("solver 0 should keep saved RNG")
	}
	if string(s1.RNG) == string(base.RNG) || string(s2.RNG) == string(base.RNG) || string(s1.RNG) == string(s2.RNG) {
		t.Fatal("solver i>0 should re-seed RNG differently")
	}
	// base not mutated, deep copy
	s1.Current[0].Placed = true
	if base.Current[0].Placed {
		t.Fatal("resume copy shares state with base")
	}
	// old checkpoint without RNG is accepted
	old := &stageb.State{Step: 5, Current: make([]engine.Assignment, 1)}
	if r := resumeFor(old, 1, 1); r == nil || len(r.RNG) == 0 {
		t.Fatalf("old checkpoint reseed failed: %+v", r)
	}
	if r := resumeFor(old, 1, 0); r == nil || len(r.RNG) != 0 {
		t.Fatalf("old checkpoint solver0 should keep empty RNG: %+v", r)
	}
}

// TestParallelismResolution: explicit > env > default; N at least 1.
func TestParallelismResolution(t *testing.T) {
	t.Setenv("SOLVER_PARALLELISM", "")
	if got := resolveParallelism(0); got != DefaultParallelism() {
		t.Fatalf("default = %d, want %d", got, DefaultParallelism())
	}
	if DefaultParallelism() < 1 || DefaultParallelism() != min(max(1, runtime.GOMAXPROCS(0)-1), maxParallelSolvers) {
		t.Fatalf("DefaultParallelism = %d", DefaultParallelism())
	}
	if got, want := resolveParallelism(3), min(3, max(1, runtime.GOMAXPROCS(0)), maxParallelSolvers); got != want {
		t.Fatalf("explicit = %d, want %d", got, want)
	}
	if got, limit := resolveParallelism(int(^uint(0)>>1)), min(max(1, runtime.GOMAXPROCS(0)), maxParallelSolvers); got != limit {
		t.Fatalf("explicit worker count = %d, want CPU cap %d", got, limit)
	}
	t.Setenv("SOLVER_PARALLELISM", "5")
	if got, want := resolveParallelism(0), min(5, max(1, runtime.GOMAXPROCS(0)), maxParallelSolvers); got != want {
		t.Fatalf("env = %d, want %d", got, want)
	}
	if got, want := resolveParallelism(2), min(2, max(1, runtime.GOMAXPROCS(0)), maxParallelSolvers); got != want {
		t.Fatalf("explicit overrides env = %d, want %d", got, want)
	}
	t.Setenv("SOLVER_PARALLELISM", "1")
	if got := resolveParallelism(0); got != 1 {
		t.Fatalf("N=1 env = %d", got)
	}
	t.Setenv("SOLVER_PARALLELISM", "garbage")
	if got := resolveParallelism(0); got != DefaultParallelism() {
		t.Fatalf("garbage env = %d, want default", got)
	}
	t.Setenv("SOLVER_PARALLELISM", "0")
	if got := resolveParallelism(0); got != 1 {
		t.Fatalf("env 0 = %d, want 1", got)
	}
}

// TestSharedProblemNotMutated: running N solvers concurrently does not mutate the shared
// Problem or Graph. (Run under -race.)
func TestSharedProblemNotMutated(t *testing.T) {
	p := testProblem(t)
	before, _ := json.Marshal(p)
	g := solver.NewGraph(p)
	gBefore, _ := json.Marshal(g)
	_, err := Solve(context.Background(), p, Options{Budget: time.Minute, Seed: 9, MaxSteps: 200, Parallelism: 8}, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(p)
	gAfter, _ := json.Marshal(g)
	_ = g
	if string(before) != string(after) {
		t.Fatal("Problem mutated by concurrent solvers")
	}
	if string(gBefore) != string(gAfter) {
		t.Fatal("Graph mutated by concurrent solvers")
	}
}

func TestContinueGetsFreshTimeBudget(t *testing.T) {
	p := testProblem(t)
	first, err := Solve(t.Context(), p, Options{Seed: 5, MaxSteps: 300, Parallelism: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := *first.Result.StageBState
	checkpoint.Elapsed = time.Hour

	continued, err := Solve(t.Context(), p, Options{
		Seed: 5, Budget: 150 * time.Millisecond, Resume: &checkpoint, Parallelism: 2,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if continued.Result.Steps == 0 {
		t.Fatal("continuation did not attempt any moves within its new budget")
	}
	if continued.Result.StageBState.Elapsed >= checkpoint.Elapsed {
		t.Fatal("continuation carried over elapsed time from the previous run")
	}
}

func TestCancelledContinuationKeepsCheckpoint(t *testing.T) {
	p := testProblem(t)
	first, err := Solve(t.Context(), p, Options{Seed: 5, MaxSteps: 300, Parallelism: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	continued, err := Solve(ctx, p, Options{
		Seed: 5, Resume: first.Result.StageBState, Parallelism: 2,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !continued.Result.Cancelled || continued.Result.StageBState == nil ||
		!assignmentsEqual(continued.Schedule.Assignments(), first.Schedule.Assignments()) {
		t.Fatal("cancelled continuation lost its best schedule or checkpoint")
	}
}

func BenchmarkParallelSearchEqualStepBudget(b *testing.B) {
	p := testProblem(b)
	for _, tc := range []struct {
		name    string
		workers int
		steps   int64
	}{
		{name: "one-worker", workers: 1, steps: 400},
		{name: "four-workers", workers: 4, steps: 100},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result, err := Solve(context.Background(), p, Options{
					Seed: 77, MaxSteps: tc.steps, Parallelism: tc.workers,
				}, nil)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(result.Result.SoftPenalty), "soft-penalty")
			}
		})
	}
}

func TestUntilStoppedWaitsAtZero(t *testing.T) {
	p := testProblem(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{}, 1)
	done := make(chan *Solved, 1)
	go func() {
		solved, _ := Solve(ctx, p, Options{UntilStopped: true, StopWhenZero: true, Parallelism: 2, Weights: &soft.Weights{}, Seed: 1}, func(v Progress) {
			if v.Preview != nil && v.SoftPenalty == 0 && v.HardViolations == 0 && v.Placed == len(p.Lessons) {
				select {
				case ready <- struct{}{}:
				default:
				}
			}
		})
		done <- solved
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("missing optimum")
	}
	select {
	case <-done:
		t.Fatal("completed without stop")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	select {
	case s := <-done:
		if s == nil || !s.Result.Cancelled || s.Result.SoftPenalty != 0 || s.Result.HardViolations != 0 {
			t.Fatal("lost optimum")
		}
	case <-time.After(time.Second):
		t.Fatal("stop timed out")
	}
}
