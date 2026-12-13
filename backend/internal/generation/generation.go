// Package generation orchestrates the timetable solver and stores its best result.
package generation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/solver"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/stageb"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// ErrEmptyCurriculum is returned when the database has no schedulable lessons.
var ErrEmptyCurriculum = errors.New("no lessons are configured")

// Options configures one generation run.
type Options struct {
	JobID        string
	Restore      *SearchState
	recorder     *searchRecorder
	Name         string
	Budget       time.Duration
	UntilStopped bool
	Seed         uint64
	// Weights overrides soft-criterion weights; nil uses soft.DefaultWeights() or WeightProfileID.
	Weights *soft.Weights
	// WeightProfileID references a stored weight profile; nil uses defaults.
	WeightProfileID *int64
	// Resume continues stage B from a saved checkpoint.
	Resume *stageb.State
	// StopWhenZero stops when hard violations and weighted soft penalty are both zero.
	StopWhenZero bool
	// Parallelism is the number of independent solvers (multistart) run in one job; N goroutines
	// share one read-only Problem and Graph, each with its own Schedule and seed (Seed + index).
	// Zero means SOLVER_PARALLELISM, else max(1, runtime.GOMAXPROCS(0)-1). One (N=1) reproduces
	// the single-solver result on the same seed.
	Parallelism int
	// MaxSteps bounds the number of attempted moves per solver; zero means no limit. With a step
	// limit (and no time pressure) a run is reproducible on the same seed; steps are summed over
	// all solvers in the result.
	MaxSteps int64
}

// Progress is a point-in-time view of the anytime search.
type Progress struct {
	Stage          string   `json:"stage"`
	Percent        int      `json:"percent"`
	Lessons        int      `json:"lessons"`
	Placed         int      `json:"placed"`
	HardViolations int      `json:"hard_violations"`
	SoftPenalty    float64  `json:"soft_penalty"`
	Steps          int64    `json:"steps"`
	Elapsed        string   `json:"elapsed"`
	Preview        *Preview `json:"preview,omitempty"`
}

// Preview is the current best in-memory timetable. It is not persisted until generation ends.
type Preview struct {
	TeachingWeeks  []int           `json:"teaching_weeks,omitempty"`
	Days           int             `json:"days"`
	PeriodsPerDay  int             `json:"periods_per_day"`
	Lessons        []PreviewLesson `json:"lessons"`
	Placed         int             `json:"placed"`
	HardViolations int             `json:"hard_violations"`
	SoftPenalty    float64         `json:"soft_penalty"`
}

// PreviewLesson is one lesson and its current solver assignment.
type PreviewLesson struct {
	Weeks           []int            `json:"weeks,omitempty"`
	Duration        int              `json:"duration,omitempty"`
	AlternatingWith domain.LessonID  `json:"alternating_with,omitempty"`
	ID              int64            `json:"id"`
	Placed          bool             `json:"placed"`
	Pinned          bool             `json:"pinned,omitempty"`
	Day             string           `json:"day,omitempty"`
	Period          int              `json:"period,omitempty"`
	Parity          string           `json:"parity,omitempty"`
	Discipline      string           `json:"discipline"`
	Kind            string           `json:"kind"`
	LocationKind    string           `json:"location_kind"`
	TeacherIDs      []int64          `json:"teacher_ids"`
	TeacherNames    []string         `json:"teacher_names"`
	TeacherMode     string           `json:"teacher_mode"`
	Teacher         string           `json:"teacher"`
	Audience        []string         `json:"audience"`
	AudienceMembers []AudienceMember `json:"audience_members,omitempty"`
	Room            string           `json:"room,omitempty"`
}

// AudienceMember identifies a whole group or one part of a subgroup division.
type AudienceMember struct {
	Group    string `json:"group"`
	Division string `json:"division,omitempty"`
	Part     uint8  `json:"part,omitempty"`
}

// Violation is a solver constraint issue.
type Violation struct {
	Rule       string  `json:"rule"`
	Message    string  `json:"message"`
	Lessons    []int64 `json:"lesson_ids"`
	Strictness string  `json:"strictness"`
}

// SoftCriterion is one soft criterion with its effective weight and weighted contribution.
type SoftCriterion struct {
	Key       string  `json:"key"`
	Title     string  `json:"title"`
	Value     float64 `json:"value"`
	Weight    float64 `json:"weight"`
	Weighted  float64 `json:"weighted"`
	Available bool    `json:"available"`
}

// Result describes the saved best schedule.
type Result struct {
	Ready                 bool           `json:"ready"`
	MissingHours          int            `json:"missing_hours"`
	MissingReasonCounts   map[string]int `json:"missing_reason_counts,omitempty"`
	SaturdayPairs         int            `json:"saturday_pairs"`
	OptionalSaturdayPairs int            `json:"optional_saturday_pairs"`
	ScheduleID            int64          `json:"schedule_id"`
	Name                  string         `json:"name"`
	Lessons               int            `json:"lessons"`
	Placed                int            `json:"placed"`
	HardViolations        int            `json:"hard_violations"`
	SoftPenalty           float64        `json:"soft_penalty"`
	Steps                 int64          `json:"steps"`
	Duration              string         `json:"duration"`
	Cancelled             bool           `json:"cancelled"`
	Violations            []Violation    `json:"violations"`
	// Soft lists every soft criterion with its value, effective weight and weighted contribution.
	Soft []SoftCriterion `json:"soft,omitempty"`
	// WeightsSnapshot is the effective soft-criterion weights used for this run.
	WeightsSnapshot map[string]float64 `json:"weights_snapshot,omitempty"`
	WeightProfileID *int64             `json:"weight_profile_id,omitempty"`
	// StageBState is a checkpoint for continuing stage B.
	StageBState *stageb.State `json:"stageb_state,omitempty"`
}

// Solved is the in-memory output of Solve before it is saved.
type Solved struct {
	Problem  *engine.Problem
	Schedule *engine.Schedule
	Result   Result
}

// Service loads the canonical problem, runs both solver stages, and persists the result.
type Service struct {
	st *store.Store
}

// New creates a generation service backed by the canonical timetable store.
func New(st *store.Store) *Service { return &Service{st: st} }

// Generate runs a solver against the current database state and saves its best schedule.
// Cancellation stops stage B but still persists the best result found so far.
func (s *Service) Generate(
	ctx context.Context,
	actor store.Actor,
	opt Options,
	report func(Progress),
) (Result, error) {
	loadCtx := ctx
	if opt.Restore != nil {
		var cancel context.CancelFunc
		loadCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	p, version, err := s.st.LoadActiveProblem(loadCtx)
	if err != nil {
		return Result{}, fmt.Errorf("load timetable data: %w", err)
	}
	weights := soft.DefaultWeights()
	if opt.Weights != nil {
		weights = *opt.Weights
	}
	var weightProfileID *int64
	if opt.WeightProfileID != nil && *opt.WeightProfileID > 0 {
		weightProfileID = opt.WeightProfileID
		if opt.Weights == nil {
			prof, err := s.st.GetWeightProfile(loadCtx, *opt.WeightProfileID)
			if err != nil {
				// A missing profile falls back to defaults; the schedule stores no dangling reference.
				slog.Warn("weight profile not found for generation, using defaults", "id", *opt.WeightProfileID, "error", err)
				weightProfileID = nil
			} else {
				weights = weightsFromProfile(prof)
			}
		}
	}
	opt.Weights = &weights
	var solved *Solved
	if opt.Restore != nil && !opt.UntilStopped {
		opt.Budget = max(time.Nanosecond, opt.Budget-opt.Restore.Elapsed)
	}
	if path := os.Getenv("TIMETABLE_SEMESTER_CONFIG"); path != "" {
		if opt.Resume != nil {
			return Result{}, fmt.Errorf("exact-week generation requires a new run")
		}
		cfg, readErr := readSemester(path)
		if readErr != nil {
			return Result{}, readErr
		}
		if err := s.prepareSearch(ctx, actor, p, &cfg, &opt); err != nil {
			return Result{}, err
		}
		solved, err = solveSemester(ctx, p, cfg, opt, report)
	} else {
		if err := s.prepareSearch(ctx, actor, p, nil, &opt); err != nil {
			return Result{}, err
		}
		solved, err = Solve(ctx, p, opt, report)
	}
	if err != nil {
		return Result{}, err
	}
	if opt.Restore != nil {
		elapsed, _ := time.ParseDuration(solved.Result.Duration)
		solved.Result.Duration = (elapsed + opt.Restore.Elapsed).String()
	}
	scheduleID, err := s.save(ctx, actor, p, solved.Schedule, solved.Result, weights, weightProfileID, opt.JobID, version)
	if err != nil {
		return Result{}, err
	}
	solved.Result.ScheduleID = scheduleID
	solved.Result.WeightsSnapshot = weightsSnapshot(weights)
	solved.Result.WeightProfileID = weightProfileID
	if report != nil {
		report(Progress{
			Stage: "completed", Percent: 100, Lessons: solved.Result.Lessons,
			Placed: solved.Result.Placed, HardViolations: solved.Result.HardViolations,
			SoftPenalty: solved.Result.SoftPenalty, Steps: solved.Result.Steps,
			Elapsed: solved.Result.Duration,
		})
	}
	return solved.Result, nil
}

// Solve runs feasibility and optimization stages in memory, reporting the best-so-far result.
//
// Multistart: one job launches N independent solvers in goroutines (N = Options.Parallelism,
// else SOLVER_PARALLELISM, else max(1, runtime.GOMAXPROCS(0)-1)). Each solver has its own
// Schedule and seed (Seed + solver number); stages A and B run fully per solver. The shared
// Problem and conflict Graph are read-only. N solvers share one time budget; at the end the
// best result is chosen (fewest unplaced lessons, then fewest hard violations, then lowest
// soft penalty, then lowest solver number) and exactly one schedule is returned. With
// StopWhenZero the first solver reaching zero hard violations and zero soft penalty cancels
// the rest. Cancellation or /stop stops every goroutine and keeps the best schedule so far;
// Result.Cancelled reflects cancellation of the caller's context, not internal early stop.
// Steps are summed across all solvers. With N=1 the result equals the single-solver output.
func Solve(ctx context.Context, p *engine.Problem, opt Options, report func(Progress)) (*Solved, error) {
	if len(p.Lessons) == 0 {
		return nil, ErrEmptyCurriculum
	}
	if opt.Name == "" {
		opt.Name = "Рабочее расписание"
	}
	if opt.UntilStopped {
		opt.StopWhenZero = false
		opt.Budget = time.Minute
	} else if opt.Budget <= 0 {
		opt.Budget = time.Minute
	}

	started := time.Now()
	weights := soft.DefaultWeights()
	if opt.Weights != nil {
		weights = *opt.Weights
	}
	if report != nil {
		report(Progress{Stage: "feasibility", Percent: 5, Lessons: len(p.Lessons)})
	}

	parallelism := resolveParallelism(opt.Parallelism)
	graph := solver.NewGraph(p) // shared read-only across solvers

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	agg := &progressAggregator{
		p: p, weights: weights, started: started, budget: opt.Budget,
		report: report, last: make([]*stageb.Snapshot, parallelism),
		steps: make([]int64, parallelism),
	}

	onSnapshot := func(i int, snap stageb.Snapshot) {
		if (opt.StopWhenZero || opt.UntilStopped) && snapshotZero(snap, weights, len(p.Lessons)) {
			cancel()
		}
		agg.update(i, snap)
	}

	outcomes := make([]solverOutcome, parallelism)
	preCancelled := ctx.Err() != nil
	var wg sync.WaitGroup
	for i := range parallelism {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			stageACtx := runCtx
			// Preserve the feasible fallback for callers that enter Solve already cancelled.
			if preCancelled && i == 0 {
				stageACtx = context.WithoutCancel(runCtx)
			}
			resume := resumeFor(opt.Resume, opt.Seed, i)
			if opt.Restore != nil {
				resume = &opt.Restore.Workers[i]
			}
			outcomes[i] = runSolver(runCtx, stageACtx, p, graph, opt, weights, opt.Seed+uint64(i), i, started, resume, onSnapshot)
		}(i)
	}
	wg.Wait()
	best := outcomes[0]
	for _, o := range outcomes[1:] {
		if better(o, best) {
			best = o
		}
	}
	// Once parked, a cancelled feasibility worker has no live RNG stream.
	// Restore such workers from the winning state on restart.
	if opt.UntilStopped {
		if opt.recorder != nil && ctx.Err() == nil && best.stageBState != nil {
			opt.recorder.last = time.Time{}
			clear(opt.recorder.state.Workers)
			for i, o := range outcomes {
				state := o.stageBState
				if state == nil {
					state = best.stageBState
				}
				opt.recorder.worker(i, *state)
			}
		}
		<-ctx.Done()
	}

	sch := best.sch
	if sch == nil {
		sch = engine.NewSchedule(p)
	}

	var totalSteps int64
	for _, o := range outcomes {
		totalSteps += o.steps
	}

	violations := hard.Check(sch, nil)
	hardViolations, _ := hard.Split(violations)
	breakdown := soft.New(p).Full(sch)
	result := Result{
		Ready: len(hardViolations) == 0,
		Name:  opt.Name, Lessons: len(p.Lessons), Placed: placedCount(sch.Assignments()),
		HardViolations: len(hardViolations), SoftPenalty: breakdown.Total(weights),
		Steps: totalSteps, Duration: time.Since(started).Round(time.Millisecond).String(),
		Cancelled: ctx.Err() != nil, Violations: convertViolations(p, violations),
		Soft:            SoftCriterias(p, sch, weights),
		WeightsSnapshot: weightsSnapshot(weights),
		StageBState:     best.stageBState,
	}
	return &Solved{Problem: p, Schedule: sch, Result: result}, nil
}

// solverOutcome is one independent solver's finished result.
type solverOutcome struct {
	solver      int
	sch         *engine.Schedule
	stageBState *stageb.State
	steps       int64
	hardViol    int
	softPenalty float64
	unplaced    int
}

// runSolver runs one full multistart branch: stage A (skipped when resuming) + stage B.
// seed is already the per-solver seed (base + solver number). It never mutates p, graph or resume.
func runSolver(
	ctx, stageACtx context.Context, p *engine.Problem, graph *solver.Graph, opt Options,
	weights soft.Weights, seed uint64, solverNo int, started time.Time,
	resume *stageb.State, onSnapshot func(int, stageb.Snapshot),
) solverOutcome {
	sch := engine.NewSchedule(p)
	if resume == nil {
		solver.BuildFeasible(graph, sch, solver.StageAOptions{
			Context: stageACtx, Seed: seed, RepairTime: min(opt.Budget/3, 10*time.Second),
		})
	}
	out := solverOutcome{solver: solverNo, sch: sch}
	optimizationBudget := opt.Budget - time.Since(started)
	if resume != nil || ctx.Err() == nil && (opt.UntilStopped || optimizationBudget > 0) {
		// Hydrate a resumed schedule even if stopped before optimization starts.
		optCtx := ctx
		if opt.UntilStopped {
			optimizationBudget = opt.Budget
		} else {
			if opt.Restore != nil && resume != nil {
				optimizationBudget += resume.Elapsed
			}
			var cancel context.CancelFunc
			optCtx, cancel = context.WithDeadline(ctx, started.Add(opt.Budget))
			defer cancel()
		}
		var capture func(stageb.State)
		if opt.recorder != nil {
			capture = func(st stageb.State) { opt.recorder.worker(solverNo, st) }
		}
		optimizer := stageb.New(graph, sch, stageb.Options{
			Weights: &weights, Budget: max(optimizationBudget, time.Nanosecond), Seed: seed, MaxSteps: opt.MaxSteps,
			OnCheckpoint: capture, UntilStopped: opt.UntilStopped, Resume: resume, StopWhenZero: opt.StopWhenZero,
			OnProgress: func(snapshot stageb.Snapshot) {
				if onSnapshot != nil {
					onSnapshot(solverNo, snapshot)
				}
			},
		})
		stats := optimizer.Run(optCtx)
		out.steps = stats.Steps
		state := optimizer.State()
		out.stageBState = &state
	}
	// score the final schedule with the same hard check used everywhere else
	violations := hard.Check(sch, nil)
	hardOnes, _ := hard.Split(violations)
	out.hardViol = len(hardOnes)
	out.softPenalty = soft.New(p).Full(sch).Total(weights)
	out.unplaced = len(p.Lessons) - placedCount(sch.Assignments())
	return out
}

// better reports whether a ranks ahead of b: fewer unplaced lessons, then fewer hard
// violations, then lower soft penalty, then lower solver number.
func better(a, b solverOutcome) bool { return less(score(a), score(b)) }

type rank struct {
	unplaced int
	hard     int
	soft     float64
	solver   int
}

func score(o solverOutcome) rank {
	return rank{unplaced: o.unplaced, hard: o.hardViol, soft: o.softPenalty, solver: o.solver}
}

func less(a, b rank) bool {
	if a.unplaced != b.unplaced {
		return a.unplaced < b.unplaced
	}
	if a.hard != b.hard {
		return a.hard < b.hard
	}
	if a.soft != b.soft {
		return a.soft < b.soft
	}
	return a.solver < b.solver
}

// snapshotZero reports a stage-B snapshot with no hard violations, no soft penalty and every
// lesson placed (zero violations AND zero penalty) — the StopWhenZero target.
func snapshotZero(s stageb.Snapshot, w soft.Weights, lessons int) bool {
	return s.HardViolations == 0 && s.Soft.Total(w) == 0 && placedCount(s.Assignments) == lessons
}

// resumeFor returns solver i's own deep copy of the checkpoint. Solver 0 keeps the saved RNG
// state for exact continuation; solver i>0 re-seeds its generator so solvers diverge while
// sharing the best assignments and step index. Each job gets a fresh time budget and scores
// the checkpoint with its effective weights. Old checkpoints without RNG use a fresh seed.
func resumeFor(base *stageb.State, seed uint64, i int) *stageb.State {
	if base == nil {
		return nil
	}
	c := *base
	c.Elapsed = 0
	if c.Best != nil {
		c.Current = c.Best.Assignments
		c.Best = nil
	}
	c.Current = slices.Clone(c.Current)
	c.RNG = slices.Clone(c.RNG)
	if i == 0 {
		return &c
	}
	si := seed + uint64(i)
	pcg := rand.NewPCG(si, si^0x9E3779B97F4A7C15)
	if rng, err := pcg.MarshalBinary(); err == nil {
		c.RNG = rng
	} else {
		c.RNG = nil
	}
	return &c
}

// resolveParallelism picks N: explicit option, else SOLVER_PARALLELISM, else
// max(1, runtime.GOMAXPROCS(0)-1). Invalid values fall back; N is at least 1.
func resolveParallelism(opt int) int {
	if opt > 0 {
		return opt
	}
	if v := os.Getenv("SOLVER_PARALLELISM"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return max(1, n)
		}
	}
	return DefaultParallelism()
}

// DefaultParallelism is the multistart width when nothing is configured.
func DefaultParallelism() int { return max(1, runtime.GOMAXPROCS(0)-1) }

// progressAggregator merges per-solver stage-B progress: best-so-far across all solvers and
// steps summed over all solvers. Safe for concurrent use.
type progressAggregator struct {
	mu         sync.Mutex
	p          *engine.Problem
	weights    soft.Weights
	started    time.Time
	budget     time.Duration
	report     func(Progress)
	reportedAt time.Time
	last       []*stageb.Snapshot
	steps      []int64
}

func (a *progressAggregator) update(i int, snap stageb.Snapshot) {
	if a.report == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// Stage B supplies its own immutable copy of the best assignments.
	a.last[i] = &snap
	a.steps[i] = snap.Step
	now := time.Now()
	if now.Sub(a.reportedAt) < 250*time.Millisecond {
		return
	}
	a.reportedAt = now
	// recompute global best-so-far across solvers (same order as final selection)
	var best *stageb.Snapshot
	bestIdx := -1
	for i, c := range a.last {
		if c == nil {
			continue
		}
		if best == nil || less(snapRank(i, *c, a.weights, len(a.p.Lessons)), snapRank(bestIdx, *best, a.weights, len(a.p.Lessons))) {
			best = c
			bestIdx = i
		}
	}
	var total int64
	for _, st := range a.steps {
		total += st
	}
	if best == nil {
		return
	}
	percent := 99
	if a.budget > 0 {
		percent = min(99, 25+int(75*time.Since(a.started).Seconds()/a.budget.Seconds()))
	}
	// report under the lock so concurrent solvers cannot race the caller's callback
	a.report(progressForAssignments(
		a.p, best.Assignments, "optimization", percent,
		best.HardViolations, best.Soft.Total(a.weights), total, time.Since(a.started),
	))
}

func snapRank(solver int, s stageb.Snapshot, w soft.Weights, lessons int) rank {
	return rank{unplaced: lessons - placedCount(s.Assignments), hard: s.HardViolations, soft: s.Soft.Total(w), solver: solver}
}

// SoftCriterias lists every soft criterion with its raw value, the effective weight and the
// weighted contribution; available marks criteria that are enabled (weight > 0) for this run.
func SoftCriterias(p *engine.Problem, sch *engine.Schedule, w soft.Weights) []SoftCriterion {
	breakdown := soft.New(p).Full(sch)
	out := make([]SoftCriterion, 0, soft.NumCriteria)
	for c := soft.Criterion(0); c < soft.NumCriteria; c++ {
		value := float64(breakdown[c])
		weight := float64(w[c])
		out = append(out, SoftCriterion{
			Key: c.Key(), Title: criterionTitle(c), Value: value, Weight: weight,
			Weighted: value * weight, Available: weight > 0,
		})
	}
	return out
}

func criterionTitle(c soft.Criterion) string {
	switch c {
	case soft.Gaps:
		return "Окна"
	case soft.BuildingTransitions:
		return "Переходы между корпусами"
	case soft.TeacherCompactness:
		return "Учебные дни преподавателей"
	case soft.MinWorkingDays:
		return "Повторы дисциплины в один день"
	case soft.CurriculumCompactness:
		return "Одиночные пары в дне"
	case soft.RoomStability:
		return "Смена аудиторий у дисциплины"
	case soft.CapacityWaste:
		return "Пустые места (десятки)"
	case soft.EdgeSlots:
		return "Первая и последняя пара"
	case soft.RoomCount:
		return "Задействовано аудиторий"
	case soft.Preferences:
		return "Нежелательные слоты"
	}
	return c.Key()
}

func (s *Service) save(
	ctx context.Context,
	actor store.Actor,
	p *engine.Problem,
	sch *engine.Schedule,
	result Result,
	weights soft.Weights,
	weightProfileID *int64, jobID string, version pgtype.Int8,
) (int64, error) {
	// Saving a full university timetable may require thousands of assignment upserts.
	// Keep persistence independent from solver cancellation, with enough time for local Postgres.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	var scheduleID int64
	snapshot := weightsSnapshot(weights)
	rawSnapshot, err := json.Marshal(snapshot)
	if err != nil {
		return 0, fmt.Errorf("marshal weights snapshot: %w", err)
	}
	var profileID pgtype.Int8
	if weightProfileID != nil {
		profileID = pgtype.Int8{Int64: *weightProfileID, Valid: true}
	}
	_, err = s.st.WithAudit(persistCtx, actor, store.Change{
		Entity: "schedule", Reason: "solver generation",
	}, func(q *db.Queries, _ pgx.Tx, change *store.Change) error {
		active, err := q.ShareActiveDataset(persistCtx)
		if err != nil {
			return err
		}
		if active != version {
			return store.ErrDatasetChanged
		}
		schedule, err := q.CreateSchedule(persistCtx, result.Name)
		if err != nil {
			return err
		}
		if err := q.UpdateScheduleWeights(persistCtx, db.UpdateScheduleWeightsParams{
			ID: schedule.ID, WeightProfileID: profileID, WeightsSnapshot: rawSnapshot,
		}); err != nil {
			return err
		}
		if sch.Semester != nil {
			raw, err := json.Marshal(engine.SemesterSnapshot{Config: sch.Semester.Config, MoreDays: sch.Semester.MoreDays, MissingReasons: sch.MissingReasons})
			if err != nil {
				return err
			}
			if err := q.SetTeachingCalendar(persistCtx, db.SetTeachingCalendarParams{ID: schedule.ID, TeachingCalendar: raw}); err != nil {
				return err
			}
		}
		for i, assignment := range sch.Assignments() {
			if !assignment.Placed {
				continue
			}
			var roomID pgtype.Int8
			if assignment.Room != engine.None {
				roomID = pgtype.Int8{Int64: int64(p.Rooms[assignment.Room].ID), Valid: true}
			}
			if err := store.WriteAssignment(persistCtx, q, db.UpsertAssignmentParams{
				ScheduleID: schedule.ID, LessonID: int64(p.Lessons[i].ID),
				Day: int16(assignment.Slot.Day), Period: int16(assignment.Slot.Period),
				Parity: db.Parity(assignment.Slot.Parity.String()), RoomID: roomID,
				Pinned: assignment.Pinned,
			}, assignment); err != nil {
				return fmt.Errorf("save lesson %d: %w", p.Lessons[i].ID, err)
			}
		}
		if jobID != "" {
			status := "completed"
			if result.Cancelled {
				status = "cancelled"
			}
			count, err := q.FinishSearch(persistCtx, db.FinishSearchParams{ID: jobID, ScheduleID: pgtype.Int8{Int64: schedule.ID, Valid: true}, Status: status})
			if err != nil {
				return err
			}
			if count != 1 {
				return errors.New("generation job already finished or missing")
			}
		}
		scheduleID = schedule.ID
		result.ScheduleID = schedule.ID
		result.WeightsSnapshot = snapshot
		result.WeightProfileID = weightProfileID
		change.EntityID = fmt.Sprint(schedule.ID)
		if sch.Semester != nil {
			change.After = map[string]any{"schedule_id": schedule.ID, "ready": result.Ready, "missing_hours": result.MissingHours, "hard_violations": result.HardViolations}
		} else {
			change.After = result
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("save generated schedule: %w", err)
	}
	return scheduleID, nil
}

func weightsFromProfile(prof db.WeightProfile) soft.Weights {
	w := soft.DefaultWeights()
	var m map[string]float64
	if len(prof.Weights) == 0 || json.Unmarshal(prof.Weights, &m) != nil {
		return w
	}
	for k, v := range m {
		if c, ok := soft.ParseCriterion(k); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			w[c] = v
		}
	}
	return w
}

func weightsSnapshot(w soft.Weights) map[string]float64 {
	out := make(map[string]float64, soft.NumCriteria)
	for c := soft.Criterion(0); c < soft.NumCriteria; c++ {
		out[c.Key()] = w[c]
	}
	return out
}

func progressForAssignments(
	p *engine.Problem,
	assignments []engine.Assignment,
	stage string,
	percent int,
	hardViolations int,
	softPenalty float64,
	steps int64,
	elapsed time.Duration,
) Progress {
	return Progress{
		Stage: stage, Percent: percent, Lessons: len(p.Lessons), Placed: placedCount(assignments),
		HardViolations: hardViolations, SoftPenalty: softPenalty, Steps: steps,
		Elapsed: elapsed.Round(time.Millisecond).String(),
		Preview: previewFor(p, assignments, hardViolations, softPenalty),
	}
}

func previewFor(p *engine.Problem, assignments []engine.Assignment, hardViolations int, softPenalty float64) *Preview {
	preview := &Preview{
		Days: int(p.Grid.Days), PeriodsPerDay: int(p.Grid.PeriodsPerDay),
		Lessons: make([]PreviewLesson, 0, len(p.Lessons)),
		Placed:  placedCount(assignments), HardViolations: hardViolations, SoftPenalty: softPenalty,
	}
	for i, lesson := range p.Lessons {
		preview.Lessons = append(preview.Lessons, DescribeLesson(p, lesson, assignments[i]))
	}
	return preview
}

// DescribeScheduleLesson supplies the display kind of a fixed event.
func DescribeScheduleLesson(s *engine.Schedule, i int32) PreviewLesson {
	view := DescribeLesson(s.P, s.P.Lessons[i], s.Assignment(i))
	if s.Semester != nil && s.Semester.Plans[i].EventKind != "" {
		view.Kind = s.Semester.Plans[i].EventKind
	}
	return view
}

// DescribeLesson builds the lesson representation shared by saved and live schedules.
func DescribeLesson(p *engine.Problem, lesson engine.Lesson, assignment engine.Assignment) PreviewLesson {
	item := PreviewLesson{
		ID: int64(lesson.ID), Discipline: p.Disciplines[lesson.Discipline].Name,
		Kind: lesson.Kind, Teacher: p.Teachers[lesson.Teacher].Name, Placed: assignment.Placed,
		Audience:        make([]string, 0, len(lesson.Units)),
		AudienceMembers: make([]AudienceMember, 0, len(lesson.Units)),
	}
	item.LocationKind = string(lesson.LocationKind.Effective())
	item.TeacherMode = lesson.TeacherMode
	for _, idx := range lesson.Teachers {
		item.TeacherIDs = append(item.TeacherIDs, int64(p.Teachers[idx].ID))
		item.TeacherNames = append(item.TeacherNames, p.Teachers[idx].Name)
	}
	for _, unitIndex := range lesson.Units {
		unit := p.Units[unitIndex]
		member := AudienceMember{Group: p.Groups[unit.Group].Name}
		label := member.Group
		if unit.Division != engine.None {
			member.Division = p.DivisionName(unit.Division)
			member.Part = unit.Part
			label += " · п/г " + strconv.Itoa(int(unit.Part))
		}
		item.Audience = append(item.Audience, label)
		item.AudienceMembers = append(item.AudienceMembers, member)
	}
	if assignment.Placed {
		item.Weeks = assignment.TeachingWeeks()
		item.Duration = assignment.Length()
		item.AlternatingWith = assignment.AlternatingWith
		item.Pinned = assignment.Pinned
		item.Day = assignment.Slot.Day.String()
		item.Period = int(assignment.Slot.Period)
		item.Parity = assignment.Slot.Parity.String()
		if assignment.Room != engine.None {
			item.Room = p.Rooms[assignment.Room].Name
		}
	}
	return item
}

func placedCount(assignments []engine.Assignment) int {
	n := 0
	for _, a := range assignments {
		if a.Placed {
			n++
		}
	}
	return n
}

func convertViolations(p *engine.Problem, violations []hard.Violation) []Violation {
	out := make([]Violation, 0, len(violations))
	for _, v := range violations {
		ids := make([]int64, 0, len(v.Lessons))
		for _, li := range v.Lessons {
			ids = append(ids, int64(p.Lessons[li].ID))
		}
		strictness := "hard"
		if v.Strictness == hard.HeavySoft {
			strictness = "heavy_soft"
		}
		out = append(out, Violation{Rule: v.Rule.String(), Message: v.Message, Lessons: ids, Strictness: strictness})
	}
	return out
}
