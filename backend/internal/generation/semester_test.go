package generation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/api"
	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/layered"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

func TestCompareVUCDaysUsesSameProblemAndChoosesMondayOnTie(t *testing.T) {
	in := engine.Input{
		Grid:        domain.Grid{Days: 5, PeriodsPerDay: 2},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Synthetic teacher"}},
		Groups:      []engine.Group{{ID: 1, Name: "Synthetic group", Size: 20, CalendarKey: "spring", Course: 3, StudyForm: "B"}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Основы военной подготовки"}},
		Lessons: []engine.LessonInput{{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1,
			SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.Online}},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	groupCalendar := calendar.GroupCalendar{Key: "spring", StartDate: "2027-02-01", EndDate: "2027-02-07",
		Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A", Confirmed: true}
	comparison, err := generation.CompareVUCDays(t.Context(), p, engine.SemesterConfig{
		Weeks: []int{1}, FirstCycle: "A", GroupCalendars: map[string]calendar.GroupCalendar{"spring": groupCalendar},
	}, generation.Options{Budget: 100 * time.Millisecond, MaxSteps: 1, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !comparison.Monday.Feasible || !comparison.Thursday.Feasible || comparison.Selected != "MO" {
		t.Fatalf("comparison = %+v; expected both candidates feasible and Monday selected on tie", comparison)
	}
	for _, candidate := range []generation.VUCDayCandidate{comparison.Monday, comparison.Thursday} {
		if len(candidate.TeacherCapacity) != 1 || candidate.TeacherCapacity[0].RequiredPairs != 1 || candidate.TeacherCapacity[0].Deficit != 0 {
			t.Fatalf("candidate %s teacher capacity = %+v", candidate.Day, candidate.TeacherCapacity)
		}
	}
}

func exactFixture() (*seed.Dataset, engine.SemesterConfig) {
	d := &seed.Dataset{
		Days: 6, PeriodsPerDay: 4, RoomTypes: []seed.RoomType{{Code: "lab", Name: "Labs"}},
		Buildings: []seed.Building{{Name: "Building"}},
		Rooms:     []seed.Room{{Name: "Room", Building: 0, Type: "lab", Capacity: 40, SourceStatus: "available"}},
		Teachers:  []seed.Teacher{{FullName: "Teacher", ShortName: "T."}},
		Groups:    []seed.Group{{Name: "G", Size: 20, Course: 1}, {Name: "H", Size: 20, Course: 1}},
		Subgroups: []seed.Subgroup{
			{Group: 0, Division: "lab", Part: 1, Size: 10},
			{Group: 0, Division: "lab", Part: 2, Size: 10},
		},
		Disciplines: []string{"Course A", "Course B"},
		Items: []seed.Item{
			{Discipline: 0, Kind: db.LessonKindLab, RoomType: "lab", Biweekly: 1, SemesterHours: 16, Audience: []seed.Member{{Group: 0, Division: "lab", Part: 1}}},
			{Discipline: 0, Kind: db.LessonKindLab, RoomType: "lab", Biweekly: 1, SemesterHours: 16, Audience: []seed.Member{{Group: 0, Division: "lab", Part: 2}}},
			{Discipline: 1, Kind: db.LessonKindLab, RoomType: "lab", Weekly: 1, SemesterHours: 32, Audience: []seed.Member{{Group: 1}}},
		},
	}
	for i := 1; i <= 4; i++ {
		d.Periods = append(d.Periods, seed.Period{Number: i, Start: i * 90, End: i*90 + 80})
	}
	return d, engine.SemesterConfig{Weeks: []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}, FirstCycle: "B"}
}

func TestExactWeekGenerationAndManualMove(t *testing.T) {
	t.Run("physical", func(t *testing.T) { checkExactWeekMove(t, false) })
	t.Run("without classrooms", func(t *testing.T) { checkExactWeekMove(t, true) })
}

func checkExactWeekMove(t *testing.T, withoutRooms bool) {
	ctx := t.Context()
	s := storetest.New(t)
	data, cfg := exactFixture()
	if withoutRooms {
		data.Rooms = nil
		data.Buildings = nil
		data.RoomTypes = nil
		for i, kind := range []string{"online", "shared_facility", "external"} {
			data.Items[i].LocationKind = kind
			data.Items[i].RoomType = ""
		}
	}
	if _, err := seed.Load(ctx, s, data); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "calendar.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", path)
	result, err := generation.New(s).Generate(ctx, seed.Actor, generation.Options{Budget: time.Second, Parallelism: 2, MaxSteps: 10, Seed: 4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready || result.MissingHours != 0 || result.HardViolations != 0 || result.OptionalSaturdayPairs != 0 {
		t.Fatalf("unexpected generation result %+v", result)
	}
	p, err := s.LoadProblem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sch, err := s.LoadSchedule(ctx, p, result.ScheduleID)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := sch.Assignment(0), sch.Assignment(1), sch.Assignment(2)
	if withoutRooms {
		for i, lesson := range p.Lessons {
			assignment := sch.Assignment(int32(i))
			if !assignment.Placed || assignment.Room != engine.None || string(lesson.LocationKind) != data.Items[i].LocationKind {
				t.Fatalf("invalid roomless placement %d", i)
			}
		}
	}
	if len(a.TeachingWeeks()) != 4 || len(b.TeachingWeeks()) != 4 || len(c.TeachingWeeks()) != 8 || a.Weeks&b.Weeks != 0 ||
		a.Duration != 2 || b.Duration != 2 || a.Slot.Day != b.Slot.Day || a.Slot.Period != b.Slot.Period ||
		a.Slot.Parity != domain.OddWeek || b.Slot.Parity != domain.EvenWeek || a.AlternatingWith != p.Lessons[1].ID || b.AlternatingWith != p.Lessons[0].ID {
		t.Fatalf("wrong exact-week placement %+v / %+v / %+v", a, b, c)
	}
	if !slices.Contains(cfg.Weeks, a.TeachingWeeks()[0]) || slices.Contains(a.TeachingWeeks(), 3) || slices.Contains(b.TeachingWeeks(), 3) {
		t.Fatal("excluded teaching week used")
	}
	day := domain.Monday
	for day == a.Slot.Day || day == c.Slot.Day {
		day++
	}
	authService := auth.NewService(s, auth.Config{Secret: []byte(strings.Repeat("t", 32))}, nil)
	handler := api.NewRouter(api.Deps{Store: s, Auth: authService})
	path = fmt.Sprintf("/api/schedules/%d/move", result.ScheduleID)
	body, _ := json.Marshal(map[string]any{"changes": []edit.Change{{Lesson: p.Lessons[0].ID, Slot: edit.Slot{Day: day.String(), Period: 2}}}})
	for _, role := range []db.UserRole{auth.RoleStudent, auth.RoleAdmin} {
		u, err := s.CreateUser(ctx, db.CreateUserParams{Login: string(role), PasswordHash: "test", Role: role})
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := authService.Tokens().Issue(auth.Principal{UserID: u.ID, Login: u.Login, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		want := http.StatusOK
		if role == auth.RoleStudent {
			want = http.StatusForbidden
		}
		if rec.Code != want {
			t.Fatalf("relocation: status %d, expected %d: %s", rec.Code, want, rec.Body.String())
		}
	}

	moved, err := s.LoadSchedule(ctx, p, result.ScheduleID)
	if err != nil {
		t.Fatal(err)
	}
	x, y := moved.Assignment(0), moved.Assignment(1)
	if x.Slot.Day != day || y.Slot.Day != day || x.Slot.Period != 2 || y.Slot.Period != 2 ||
		x.Weeks != a.Weeks || y.Weeks != b.Weeks || x.Room != a.Room || y.Room != b.Room || len(hard.Check(moved, nil)) != 0 {
		t.Fatalf("linked move did not preserve the exact calendar: %+v / %+v", x, y)
	}
	difference := layered.Compare(p, sch.Assignments(), moved.Assignments())
	if difference.ChangedLessons != 2 || difference.ChangedWeeks != 8 || difference.TimeChanges != 8 || difference.Cost == 0 {
		t.Fatalf("linked move layer difference = %+v; want both partners charged for their teaching weeks", difference)
	}
	_, err = s.Pool().Exec(ctx, "UPDATE assignments SET period = 1 WHERE schedule_id = $1 AND lesson_id = $2", result.ScheduleID, p.Lessons[0].ID)
	if !store.IsCheckViolation(err) {
		t.Fatalf("database accepted a broken link: %v", err)
	}
}

func TestAmbiguousExactWeekLabsRequireReview(t *testing.T) {
	s := storetest.New(t)
	data, cfg := exactFixture()
	data.Items = append(data.Items, data.Items[0])
	if _, err := seed.Load(t.Context(), s, data); err != nil {
		t.Fatal(err)
	}
	p, err := s.LoadProblem(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.BuildSemester(p, cfg); err == nil {
		t.Fatal("ambiguous linking was accepted")
	}
	cfg.Alternating = [][2]int64{{1, 2}}
	semester, err := engine.BuildSemester(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if semester.Plans[0].Partner == 0 || semester.Plans[3].Partner != 0 {
		t.Fatal("manual match did not leave the other lab standalone")
	}
}

func TestSaturdayOpensOnlyWhenRequired(t *testing.T) {
	for _, required := range []bool{false, true} {
		name := "fallback"
		if required {
			name = "saturday-only"
		}
		t.Run(name, func(t *testing.T) {
			s := storetest.New(t)
			data, cfg := exactFixture()
			if _, err := seed.Load(t.Context(), s, data); err != nil {
				t.Fatal(err)
			}
			cfg.Rules = []engine.SlotRule{
				{Days: []string{"MO", "SA"}, Periods: []uint8{1, 2}, Allow: true},
			}
			if required {
				cfg.Rules = append(cfg.Rules, engine.SlotRule{Item: 3, Days: []string{"SA"}, Allow: true})
			}
			path := filepath.Join(t.TempDir(), "calendar.json")
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TIMETABLE_SEMESTER_CONFIG", path)
			r, err := generation.New(s).Generate(t.Context(), seed.Actor, generation.Options{Budget: time.Second, MaxSteps: 8, Parallelism: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Ready || r.SaturdayPairs != 16 || required && r.OptionalSaturdayPairs != 0 || !required && r.OptionalSaturdayPairs != 16 {
				t.Fatalf("unexpected Saturday load: %+v", r)
			}
		})
	}
}

func TestUntilStoppedBothGenerators(t *testing.T) {
	s := storetest.New(t)
	data, cfg := exactFixture()
	if _, err := seed.Load(t.Context(), s, data); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "semester.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"classic", "semester"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("TIMETABLE_SEMESTER_CONFIG", "")
			if mode == "semester" {
				t.Setenv("TIMETABLE_SEMESTER_CONFIG", path)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			preview := make(chan struct{}, 1)
			done := make(chan error, 1)
			go func() {
				r, err := generation.New(s).Generate(ctx, seed.Actor, generation.Options{UntilStopped: true, Budget: time.Millisecond, Parallelism: 2, Seed: 4, StopWhenZero: true, MaxSteps: 10}, func(p generation.Progress) {
					if p.Preview != nil {
						select {
						case preview <- struct{}{}:
						default:
						}
					}
				})
				if err == nil && (!r.Cancelled || r.ScheduleID == 0 || r.Placed == 0) {
					err = fmt.Errorf("invalid result after stop")
				}
				done <- err
			}()
			select {
			case <-preview:
			case err := <-done:
				t.Fatalf("ended before preview: %v", err)
			case <-ctx.Done():
				t.Fatal("no preview")
			}
			select {
			case err := <-done:
				t.Fatalf("ended without stop: %v", err)
			case <-time.After(50 * time.Millisecond):
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("stop timed out")
			}
		})
	}
}

func TestSemesterSearchRecovery(t *testing.T) {
	st := storetest.New(t)
	data, cfg := exactFixture()
	if _, err := seed.Load(t.Context(), st, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "calendar.json")
	writeCalendar := func() {
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeCalendar()
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", path)
	svc := generation.New(st)
	run := func(id string, restore *generation.SearchState) (generation.Result, error) {
		_, err := st.Pool().Exec(t.Context(), "INSERT INTO schedule_jobs(id,name,status,budget_seconds) VALUES ($1,'synthetic','running',0)", id)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		return svc.Generate(ctx, seed.Actor, generation.Options{JobID: id, Restore: restore, UntilStopped: true, Parallelism: 2, MaxSteps: 5, Seed: 21}, func(p generation.Progress) {
			if p.Preview != nil {
				cancel()
			}
		})
	}
	first, err := run("original", nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := svc.ReadSearch(t.Context(), "original")
	if err != nil || saved.Semester == nil {
		t.Fatalf("read semester: %v", err)
	}
	second, err := run("restored", saved)
	if err != nil {
		t.Fatal(err)
	}
	if second.Placed == 0 || second.Placed != first.Placed || second.SoftPenalty != first.SoftPenalty || second.Steps != first.Steps {
		t.Fatal("lost restored semester best")
	}
	cfg.FirstCycle = "A"
	writeCalendar()
	if _, err := run("changed", saved); !errors.Is(err, generation.ErrIncompatibleSearch) {
		t.Fatalf("changed calendar: %v", err)
	}
}

func TestImportedExactDatasetUsesSemesterSolverWithoutEnvironment(t *testing.T) {
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", "")
	st := storetest.New(t)
	ctx := t.Context()
	data, _ := exactFixture()
	portable := seed.PortableFromDataset(data, "Synthetic exact source")
	portable.ExactWeeks = true
	portable.SemesterWeeks = 16
	version, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic exact", portable)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ActivateVersion(ctx, st, seed.Actor, version); err != nil {
		t.Fatal(err)
	}
	result, err := generation.New(st).Generate(ctx, seed.Actor, generation.Options{Budget: time.Second, MaxSteps: 5, Parallelism: 1, Seed: 4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready {
		t.Fatal("unconfirmed imported calendar marked ready")
	}
	p, err := st.LoadProblem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.LoadSchedule(ctx, p, result.ScheduleID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Semester == nil || len(saved.Semester.Config.Weeks) != 16 {
		t.Fatal("exact-week imported source ran legacy weekly generation")
	}
}
