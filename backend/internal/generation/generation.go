// Package generation orchestrates the timetable solver and stores its best result.
package generation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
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

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/solver"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/layered"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/stageb"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// ErrEmptyCurriculum is returned when the database has no schedulable lessons.
var ErrEmptyCurriculum = errors.New("no lessons are configured")

// Options configures one generation run.
type Options struct {
	// Semester explicitly selects exact-week generation. The environment is a fallback for existing launchers.
	Semester *engine.SemesterConfig
	JobID    string
	Restore  *SearchState
	// OnInitialInputs persists worker inputs to the recoverable job view.
	OnInitialInputs func(map[string]float64, *int64)
	recorder        *searchRecorder
	Name            string
	Budget          time.Duration
	UntilStopped    bool
	Seed            uint64
	// Weights overrides soft-criterion weights; nil uses soft.DefaultWeights() or WeightProfileID.
	Weights *soft.Weights
	// HistoricalPreferences is populated from explicit, active-dataset confirmations.
	HistoricalPreferences preferences.Set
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
	// Non-nil only in the controlled, in-package synthetic performance harness.
	semesterMetrics          *semesterPhaseMetrics
	experimentalWideSemester bool

	// MaxSteps bounds the number of attempted moves per solver; zero means no limit. With a step
	// limit (and no time pressure) a run is reproducible on the same seed; steps are summed over
	// all solvers in the result.
	MaxSteps             int64
	Layer                engine.StudyFormLayer
	ScenarioID           int64
	VUCVersionID         int64
	ParentScheduleID     int64
	InitialAssignments   []engine.Assignment
	ReferenceAssignments []engine.Assignment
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
	MissingDiagnostics *hard.MissingDiagnostic `json:"missing_diagnostics,omitempty"`
	TeachingWeeks      []int                   `json:"teaching_weeks,omitempty"`
	Days               int                     `json:"days"`
	PeriodsPerDay      int                     `json:"periods_per_day"`
	Lessons            []PreviewLesson         `json:"lessons"`
	Placed             int                     `json:"placed"`
	HardViolations     int                     `json:"hard_violations"`
	SoftPenalty        float64                 `json:"soft_penalty"`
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
	RoomReason      string           `json:"room_reason,omitempty"`
	DisplayRoom     string           `json:"display_room,omitempty"`
	Place           string           `json:"place,omitempty"`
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
	MissingDiagnostics    *hard.MissingDiagnostic    `json:"missing_diagnostics,omitempty"`
	Layer                 engine.StudyFormLayer      `json:"layer,omitempty"`
	RemainingLessonIDs    []int64                    `json:"remaining_lesson_ids,omitempty"`
	VUCDay                string                     `json:"vuc_day,omitempty"`
	ChangesFromPrevious   layered.Difference         `json:"changes_from_previous,omitempty"`
	ChangesFromFirstLayer layered.Difference         `json:"changes_from_first_layer,omitempty"`
	Ready                 bool                       `json:"ready"`
	CalendarsConfirmed    bool                       `json:"calendars_confirmed"`
	SurplusHours          int                        `json:"surplus_hours,omitempty"`
	CourseTerms           []engine.CourseTermSummary `json:"course_terms,omitempty"`
	MissingHours          int                        `json:"missing_hours"`
	MissingReasonCounts   map[string]int             `json:"missing_reason_counts,omitempty"`
	Warnings              []string                   `json:"warnings,omitempty"`
	SaturdayPairs         int                        `json:"saturday_pairs"`
	OptionalSaturdayPairs int                        `json:"optional_saturday_pairs"`
	ScheduleID            int64                      `json:"schedule_id"`
	Name                  string                     `json:"name"`
	Lessons               int                        `json:"lessons"`
	Placed                int                        `json:"placed"`
	HardViolations        int                        `json:"hard_violations"`
	SoftPenalty           float64                    `json:"soft_penalty"`
	Steps                 int64                      `json:"steps"`
	Duration              string                     `json:"duration"`
	Cancelled             bool                       `json:"cancelled"`
	Violations            []Violation                `json:"violations"`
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
	if opt.Layer == "" && opt.ParentScheduleID != 0 {
		return Result{}, errors.New("parent schedule requires a generation layer")
	}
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
	if opt.ScenarioID > 0 {
		var scenarioVersion int64
		if err := s.st.Pool().QueryRow(loadCtx, `SELECT dataset_version_id FROM planning_scenarios WHERE id=$1 AND owner_id=$2`, opt.ScenarioID, actor.ID).Scan(&scenarioVersion); err != nil {
			return Result{}, fmt.Errorf("load scenario dataset version: %w", err)
		}
		if !version.Valid || version.Int64 != scenarioVersion {
			return Result{}, store.ErrDatasetChanged
		}
		if opt.ParentScheduleID > 0 {
			var parentVersion pgtype.Int8
			if err := s.st.Pool().QueryRow(loadCtx, `SELECT dataset_version_id FROM schedules WHERE id=$1`, opt.ParentScheduleID).Scan(&parentVersion); err != nil {
				return Result{}, fmt.Errorf("load parent schedule dataset version: %w", err)
			}
			if !parentVersion.Valid || parentVersion.Int64 != scenarioVersion {
				return Result{}, store.ErrDatasetChanged
			}
		}
	}
	confirmed, err := s.st.ListConfirmedHistoricalObservations(loadCtx, version.Int64)
	if err != nil {
		return Result{}, fmt.Errorf("load confirmed historical preferences: %w", err)
	}
	observations := make([]preferences.Observation, 0, len(confirmed))
	for _, row := range confirmed {
		day, parseErr := domain.ParseDay(row.Day)
		if parseErr != nil || row.Period < 1 || row.Period > int(p.Grid.PeriodsPerDay) {
			continue
		}
		observations = append(observations, preferences.Observation{
			ActivityID: row.ActivityID, Day: day, Period: uint8(row.Period), Room: row.Room,
		})
	}
	opt.HistoricalPreferences = preferences.Aggregate(observations)
	addCorroboratedHistoricalRooms(p, opt.HistoricalPreferences)
	var parent *engine.Schedule
	if opt.ParentScheduleID > 0 {
		parent, err = s.st.LoadSchedule(loadCtx, p, opt.ParentScheduleID)
		if err != nil {
			return Result{}, fmt.Errorf("load parent layer schedule: %w", err)
		}
	}
	if opt.Layer != "" {
		var reference *engine.Schedule
		if opt.Layer == engine.LayerAllForms && opt.ScenarioID > 0 {
			var referenceID int64
			err := s.st.Pool().QueryRow(loadCtx, `SELECT schedule_id FROM planning_versions WHERE scenario_id=$1 AND layer=$2 AND schedule_id IS NOT NULL ORDER BY id LIMIT 1`, opt.ScenarioID, string(engine.LayerFullTime)).Scan(&referenceID)
			if err == nil {
				reference, err = s.st.LoadSchedule(loadCtx, p, referenceID)
				if err != nil {
					return Result{}, fmt.Errorf("load first-layer schedule: %w", err)
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return Result{}, fmt.Errorf("load first-layer schedule reference: %w", err)
			}
		}
		forms, err := opt.Layer.Forms()
		if err != nil {
			return Result{}, err
		}
		p, err = engine.FilterStudyForms(p, forms...)
		if err != nil {
			return Result{}, fmt.Errorf("filter generation layer: %w", err)
		}
		opt.InitialAssignments = make([]engine.Assignment, len(p.Lessons))
		if parent != nil {
			for i, lesson := range p.Lessons {
				if previous, ok := parent.P.LessonIndex(lesson.ID); ok {
					opt.InitialAssignments[i] = parent.Assignment(previous)
				}
			}
		}
		if reference != nil {
			opt.ReferenceAssignments = make([]engine.Assignment, len(p.Lessons))
			for i, lesson := range p.Lessons {
				if previous, ok := reference.P.LessonIndex(lesson.ID); ok {
					opt.ReferenceAssignments[i] = reference.Assignment(previous)
				}
			}
		}
		if len(p.Lessons) == 0 {
			return Result{}, ErrEmptyCurriculum
		}
	}
	weights := soft.DefaultWeights()
	if opt.Weights != nil {
		weights = *opt.Weights
	}
	var weightProfileID *int64
	var weightProfileName string
	if opt.WeightProfileID != nil && *opt.WeightProfileID > 0 {
		weightProfileID = opt.WeightProfileID
		prof, profileErr := s.st.GetWeightProfile(loadCtx, *opt.WeightProfileID)
		if profileErr == nil {
			weightProfileName = prof.Name
		}
		if opt.Weights == nil {
			if profileErr != nil {
				// A missing profile falls back to defaults; the schedule stores no dangling reference.
				slog.Warn("weight profile not found for generation, using defaults", "id", *opt.WeightProfileID, "error", profileErr)
				weightProfileID = nil
			} else {
				weights = weightsFromProfile(prof)
			}
		}
	}
	opt.Weights = &weights
	if opt.JobID != "" && opt.OnInitialInputs != nil {
		var datasetID *int64
		if version.Valid {
			datasetID = &version.Int64
		}
		effective := weightsSnapshot(weights)
		if err := s.st.RecordRunInputs(loadCtx, opt.JobID, datasetID, effective, weightProfileID, weightProfileName); err != nil {
			return Result{}, fmt.Errorf("record initial run inputs: %w", err)
		}
		opt.OnInitialInputs(effective, weightProfileID)
	}
	// Exact-week imports must select the semester solver in production even
	// when the server was started without a private configuration file.
	importedCalendar := false
	if opt.Semester == nil && os.Getenv("TIMETABLE_SEMESTER_CONFIG") == "" && version.Valid {
		source, err := seed.ReadPortableVersion(loadCtx, s.st, version.Int64)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Result{}, fmt.Errorf("load semester source metadata: %w", err)
		}
		if err == nil && source.ExactWeeks {
			opt.Semester = &engine.SemesterConfig{Weeks: make([]int, source.SemesterWeeks), FirstCycle: "A"}
			for i := range opt.Semester.Weeks {
				opt.Semester.Weeks[i] = i + 1
			}
			opt.Semester.CalendarWeekSubsets = true
			importedCalendar = true
		}
	}
	var solved *Solved
	if opt.VUCVersionID > 0 && opt.Semester == nil && os.Getenv("TIMETABLE_SEMESTER_CONFIG") == "" {
		return Result{}, errors.New("a pinned VUC day requires exact-week generation")
	}
	if opt.Restore != nil && !opt.UntilStopped {
		opt.Budget = max(time.Nanosecond, opt.Budget-opt.Restore.Elapsed)
	}
	if path := os.Getenv("TIMETABLE_SEMESTER_CONFIG"); opt.Semester != nil || path != "" {
		if opt.Resume != nil {
			return Result{}, fmt.Errorf("exact-week generation requires a new run")
		}
		var cfg engine.SemesterConfig
		if opt.Semester != nil {
			cfg = *opt.Semester
			cfg.GroupCalendars = maps.Clone(cfg.GroupCalendars)
		} else {
			cfg, err = readSemester(path)
			if err != nil {
				return Result{}, err
			}
		}
		if opt.VUCVersionID > 0 {
			var day string
			if err := s.st.Pool().QueryRow(loadCtx, `SELECT v.vuc_day FROM planning_versions v WHERE v.id=$1 AND v.scenario_id=$2 AND v.vuc_day IN ('MO','TH')`, opt.VUCVersionID, opt.ScenarioID).Scan(&day); err != nil {
				return Result{}, fmt.Errorf("load pinned VUC day: %w", err)
			}
			cfg.VUCDay = day
		}
		storedCalendars, readErr := s.st.ListGroupCalendars(loadCtx)
		if readErr != nil {
			return Result{}, fmt.Errorf("load group calendars: %w", readErr)
		}
		if len(storedCalendars) != 0 {
			if cfg.GroupCalendars == nil {
				cfg.GroupCalendars = make(map[string]calendar.GroupCalendar)
			}
			for _, row := range storedCalendars {
				var c calendar.GroupCalendar
				if err := json.Unmarshal(row.Payload, &c); err != nil {
					return Result{}, fmt.Errorf("decode group calendar %q: %w", row.Key, err)
				}
				cfg.GroupCalendars[row.Key] = c
			}
		}
		if importedCalendar {
			applyImportedCalendars(&cfg, p)
			// A continuation or cumulative layer must keep the occurrence shape
			// of its baseline (legacy calendars predate the two-week seed).
			cfg.TwoWeekTemplate = parent == nil || parent.Semester != nil && parent.Semester.Config.TwoWeekTemplate
			cfg.CourseTermsEnabled = parent == nil || parent.Semester != nil && parent.Semester.Config.CourseTermsEnabled
			if opt.ScenarioID > 0 {
				if err := s.applyPinnedCourseTerms(loadCtx, &cfg, opt.ScenarioID); err != nil {
					return Result{}, err
				}
			}
		}
		if parent != nil && parent.Semester != nil {
			cfg.VUCUnassignedPolicy = parent.Semester.Config.VUCUnassignedPolicy
		} else if cfg.VUCUnassignedPolicy == "" {
			cfg.VUCUnassignedPolicy = engine.VUCReviewUnassigned
		}
		cfg.ExactStudyPeriod = cfg.ExactStudyPeriod || parent == nil || parent.Semester != nil && parent.Semester.Config.ExactStudyPeriod
		allowLegacyRules := cfg.RuleVersion == 0
		if cfg.RuleVersion == 0 {
			cfg.RuleVersion = constraints.Current
		}
		if opt.Layer != "" {
			cfg = engine.FilterSemesterConfig(cfg, p)
		}
		if opt.Restore != nil {
			cfg = checkpointCalendarConfig(p, cfg, opt, allowLegacyRules, importedCalendar)
		}
		if opt.Restore == nil {
			engine.FreezeExternalPE(&cfg, p)
		}
		if err := s.prepareSearch(ctx, actor, p, &cfg, &opt); err != nil {
			return Result{}, err
		}
		solved, err = solveSemester(ctx, p, cfg, opt, report)
	} else {
		if len(p.ExternalPE) > 0 {
			return Result{}, fmt.Errorf("external PE requires exact-week generation")
		}
		if err := checkLegacyVUC(p); err != nil {
			return Result{}, err
		}
		for _, teacher := range p.Teachers {
			if len(teacher.DatedBlocks) > 0 {
				return Result{}, fmt.Errorf("dated teacher availability requires exact-week generation")
			}
		}
		if err := s.prepareSearch(ctx, actor, p, nil, &opt); err != nil {
			return Result{}, err
		}
		solved, err = Solve(ctx, p, opt, report)
	}
	if err != nil {
		return Result{}, err
	}
	if opt.Layer != "" {
		solved.Result.Layer = opt.Layer
		solved.Result.ChangesFromPrevious = layered.Compare(p, opt.InitialAssignments, solved.Schedule.Assignments())
		if len(opt.ReferenceAssignments) > 0 {
			solved.Result.ChangesFromFirstLayer = layered.Compare(p, opt.ReferenceAssignments, solved.Schedule.Assignments())
		}
		solved.Result.RemainingLessonIDs = hard.OutstandingLessonIDs(solved.Schedule)
		if len(solved.Result.RemainingLessonIDs) != 0 || solved.Result.HardViolations != 0 {
			solved.Result.Warnings = append(solved.Result.Warnings, "layer incomplete: remaining lessons or hard violations prevent approval")
			solved.Result.Ready = false
		}
	}
	if opt.Restore != nil {
		elapsed, _ := time.ParseDuration(solved.Result.Duration)
		solved.Result.Duration = (elapsed + opt.Restore.Elapsed).String()
	}
	var persistStart time.Time
	if opt.semesterMetrics != nil {
		persistStart = time.Now()
	}
	scheduleID, err := s.save(ctx, actor, p, solved.Schedule, solved.Result, weights, weightProfileID, opt.JobID, version, opt)
	if opt.semesterMetrics != nil {
		opt.semesterMetrics.persist = time.Since(persistStart)
	}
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
			Preview: previewFor(p, solved.Schedule.Assignments(), solved.Result.HardViolations, solved.Result.SoftPenalty),
		})
	}
	return solved.Result, nil
}

// checkpointCalendarConfig preserves the stored occurrence shape; introducing
// a calendar seed does not silently reinterpret checkpoints from earlier
// engine versions. prepareSearch still rejects any unmatched fingerprint.
func checkpointCalendarConfig(p *engine.Problem, cfg engine.SemesterConfig, opt Options, allowLegacyRules, imported bool) engine.SemesterConfig {
	reconciled := matchCheckpointCalendarConfig(p, cfg, opt, allowLegacyRules, imported)
	if digest, err := inputDigest(p, &reconciled, opt); err == nil && digest == opt.Restore.Input {
		return reconciled
	}
	if cfg.VUCUnassignedPolicy == engine.VUCReviewUnassigned {
		legacy := cfg
		legacy.VUCUnassignedPolicy = ""
		candidate := matchCheckpointCalendarConfig(p, legacy, opt, allowLegacyRules, imported)
		if digest, err := inputDigest(p, &candidate, opt); err == nil && digest == opt.Restore.Input {
			return candidate
		}
	}
	return cfg
}

func matchCheckpointCalendarConfig(p *engine.Problem, cfg engine.SemesterConfig, opt Options, allowLegacyRules, imported bool) engine.SemesterConfig {
	if digest, err := inputDigest(p, &cfg, opt); err == nil && digest == opt.Restore.Input {
		return cfg
	}
	legacy := cfg
	templates, modes, versions := []bool{cfg.TwoWeekTemplate}, []bool{cfg.CourseTermsEnabled}, []int{cfg.RuleVersion}
	if imported && cfg.TwoWeekTemplate {
		templates = append(templates, false)
	}
	if imported && cfg.CourseTermsEnabled && len(cfg.CourseTerms) == 0 {
		modes = append(modes, false)
	}
	if allowLegacyRules && cfg.RuleVersion != 0 {
		versions = append(versions, 0)
	}
	studyModes := []bool{cfg.ExactStudyPeriod}
	if cfg.ExactStudyPeriod {
		studyModes = append(studyModes, false)
	}
	for _, studyMode := range studyModes {
		legacy.ExactStudyPeriod = studyMode
		for _, template := range templates {
			for _, mode := range modes {
				for _, rules := range versions {
					legacy.TwoWeekTemplate, legacy.CourseTermsEnabled, legacy.RuleVersion = template, mode, rules
					if studyMode == cfg.ExactStudyPeriod && template == cfg.TwoWeekTemplate && mode == cfg.CourseTermsEnabled && rules == cfg.RuleVersion {
						continue
					}
					if digest, err := inputDigest(p, &legacy, opt); err == nil && digest == opt.Restore.Input {
						return legacy
					}
				}
			}
		}
	}
	return cfg
}

// applyImportedCalendars builds the common numbered week axis from the calendars
// of groups participating in this run. Different date axes remain a draft.
func applyImportedCalendars(cfg *engine.SemesterConfig, p *engine.Problem) {
	weeks := make(map[int]bool)
	firstCycle := ""
	firstWeek := 53
	for _, group := range p.Groups {
		c, ok := cfg.GroupCalendars[group.CalendarKey]
		if !ok {
			continue
		}
		if len(c.Weeks) > 0 && c.Weeks[0] < firstWeek {
			firstWeek = c.Weeks[0]
			firstCycle = c.FirstCycle
		}
		for _, week := range c.Weeks {
			weeks[week] = true
		}
	}
	if len(weeks) == 0 {
		return
	}
	cfg.Weeks = slices.Sorted(maps.Keys(weeks))
	cfg.FirstCycle = firstCycle
}

var errLegacyVUC = errors.New("individual VUC days require exact-week generation")

func checkLegacyVUC(p *engine.Problem) error {
	if slices.ContainsFunc(p.Groups, func(g engine.Group) bool { return g.VUCDay != "" }) {
		return errLegacyVUC
	}
	return nil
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
	if len(p.ExternalPE) > 0 {
		return nil, fmt.Errorf("external PE requires exact-week generation")
	}
	if err := checkLegacyVUC(p); err != nil {
		return nil, err
	}
	if len(p.Lessons) == 0 {
		return nil, ErrEmptyCurriculum
	}
	if slices.ContainsFunc(p.Lessons, func(l engine.Lesson) bool { return l.DraftReserve }) {
		return nil, errors.New("draft reserve occurrences require exact-week generation")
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
	breakdown := soft.NewWithHistory(p, opt.HistoricalPreferences).Full(sch)
	placed := placedCount(sch.Assignments())
	result := Result{
		// Completion is independent of job termination: a saved partial schedule can
		// finish normally, but it must never advertise itself as ready to publish.
		Ready: placed == len(p.Lessons) && len(hardViolations) == 0,
		Name:  opt.Name, Lessons: len(p.Lessons), Placed: placed,
		HardViolations: len(hardViolations), SoftPenalty: breakdown.Total(weights),
		Steps: totalSteps, Duration: time.Since(started).Round(time.Millisecond).String(),
		Cancelled: ctx.Err() != nil, Violations: convertViolations(p, violations),
		Soft:            SoftCriterias(p, sch, weights, opt.HistoricalPreferences),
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
	for l, assignment := range opt.InitialAssignments {
		if l < len(p.Lessons) && assignment.Placed {
			_ = sch.Set(int32(l), assignment)
		}
	}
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
			Baseline: opt.InitialAssignments, LayeredChangeCost: opt.Layer != "",
			HistoricalPreferences: opt.HistoricalPreferences,
			OnCheckpoint:          capture, UntilStopped: opt.UntilStopped, Resume: resume, StopWhenZero: opt.StopWhenZero,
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
	out.softPenalty = soft.NewWithHistory(p, opt.HistoricalPreferences).Full(sch).Total(weights)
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
	limit := min(max(1, runtime.GOMAXPROCS(0)), maxParallelSolvers)
	if opt > 0 {
		return min(opt, limit)
	}
	if v := os.Getenv("SOLVER_PARALLELISM"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return min(max(1, n), limit)
		}
	}
	return min(DefaultParallelism(), limit)
}

// DefaultParallelism is the multistart width when nothing is configured.
const maxParallelSolvers = 8

// DefaultParallelism selects the default solver count from GOMAXPROCS, reserving one processor when possible.
func DefaultParallelism() int { return min(max(1, runtime.GOMAXPROCS(0)-1), maxParallelSolvers) }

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
	// Keep each worker's published candidate monotonic under the same ordering
	// used for final multistart selection. A late inferior snapshot must not
	// replace the preview that callers already observed.
	if previous := a.last[i]; previous == nil || less(
		snapRank(i, snap, a.weights, len(a.p.Lessons)),
		snapRank(i, *previous, a.weights, len(a.p.Lessons)),
	) {
		a.last[i] = &snap
	}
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
func SoftCriterias(p *engine.Problem, sch *engine.Schedule, w soft.Weights, history ...preferences.Set) []SoftCriterion {
	var historyPreferences preferences.Set
	if len(history) > 0 {
		historyPreferences = history[0]
	}
	breakdown := soft.NewWithHistory(p, historyPreferences).Full(sch)
	out := make([]SoftCriterion, 0, soft.NumCriteria)
	for _, c := range soft.OrderedCriteria() {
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
	case soft.SubgroupGaps:
		return "Окна подгрупп"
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
	case soft.StudyPeriod:
		return "Время по курсу и уровню обучения"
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
	opt Options,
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
	}, func(q *db.Queries, tx pgx.Tx, change *store.Change) error {
		active, err := q.ShareActiveDataset(persistCtx)
		if err != nil {
			return err
		}
		if active != version {
			return store.ErrDatasetChanged
		}
		if opt.ScenarioID > 0 {
			var scenarioVersion int64
			if err := tx.QueryRow(persistCtx, `SELECT dataset_version_id FROM planning_scenarios WHERE id=$1 AND owner_id=$2`, opt.ScenarioID, actor.ID).Scan(&scenarioVersion); err != nil {
				return err
			}
			if !version.Valid || scenarioVersion != version.Int64 {
				return store.ErrDatasetChanged
			}
			if opt.ParentScheduleID > 0 {
				var parentVersion pgtype.Int8
				if err := tx.QueryRow(persistCtx, `SELECT dataset_version_id FROM schedules WHERE id=$1`, opt.ParentScheduleID).Scan(&parentVersion); err != nil {
					return err
				}
				if !parentVersion.Valid || parentVersion.Int64 != scenarioVersion {
					return store.ErrDatasetChanged
				}
			}
		}
		schedule, err := q.CreateSchedule(persistCtx, result.Name)
		if err != nil {
			return err
		}
		if err := store.SaveScheduleHistoryPreferences(persistCtx, tx, schedule.ID, opt.HistoricalPreferences); err != nil {
			return err
		}
		if err := q.UpdateScheduleWeights(persistCtx, db.UpdateScheduleWeightsParams{
			ID: schedule.ID, WeightProfileID: profileID, WeightsSnapshot: rawSnapshot,
		}); err != nil {
			return err
		}
		if sch.Semester != nil {
			raw, err := json.Marshal(engine.SemesterSnapshot{Config: sch.Semester.Config, MoreDays: sch.Semester.MoreDays, MissingReasons: sch.MissingReasons, PlannedSurplusHours: sch.Semester.PlannedSurplusHours})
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
		if opt.ScenarioID > 0 && opt.Layer != "" {
			result.ScheduleID = schedule.ID
			resultJSON, err := json.Marshal(result)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(persistCtx, `UPDATE schedule_jobs SET result=$2,updated_at=now() WHERE id=$1`, jobID, resultJSON); err != nil {
				return err
			}
			if _, err := tx.Exec(persistCtx, `UPDATE planning_layer_state SET active_job_id=NULL,parent_schedule_id=$2,updated_at=now() WHERE scenario_id=$1 AND active_job_id=$3 AND current_layer=$4`, opt.ScenarioID, schedule.ID, jobID, string(opt.Layer)); err != nil {
				return err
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
	if s.Semester != nil {
		plan := s.Semester.Plans[i]
		if plan.EventKind != "" {
			view.Kind = plan.EventKind
		}
		if plan.LocationKind != "" {
			view.LocationKind = string(plan.LocationKind.Effective())
		}
	}
	switch domain.LocationKind(view.LocationKind).Effective() {
	case domain.SharedFacility:
		view.Place = view.DisplayRoom
	case domain.Online:
		view.Place = "Онлайн"
	case domain.External:
		view.Place = view.DisplayRoom
	default:
		return view
	}
	view.Room, view.DisplayRoom = "", ""
	return view
}

// DescribeLesson builds the lesson representation shared by saved and live schedules.
func DescribeLesson(p *engine.Problem, lesson engine.Lesson, assignment engine.Assignment) PreviewLesson {
	teacher := ""
	if lesson.Teacher >= 0 && int(lesson.Teacher) < len(p.Teachers) {
		teacher = p.Teachers[lesson.Teacher].Name
	}
	item := PreviewLesson{
		ID: int64(lesson.ID), Discipline: p.Disciplines[lesson.Discipline].Name,
		Kind: lesson.Kind, Teacher: teacher, Placed: assignment.Placed,
		Audience:        make([]string, 0, len(lesson.Units)),
		AudienceMembers: make([]AudienceMember, 0, len(lesson.Units)),
	}
	item.LocationKind = string(lesson.LocationKind.Effective())
	item.DisplayRoom = lesson.DisplayRoom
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
			switch soft.RoomDepartmentRank(lesson, p.Rooms[assignment.Room]) {
			case 1:
				item.RoomReason = "Общая аудитория"
			case 2:
				item.RoomReason = "У аудитории нет подтверждённой кафедры"
			case 3:
				item.RoomReason = "Использована подходящая аудитория другой кафедры"
			}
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
