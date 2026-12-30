package generation

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

// The elapsed write includes a real commit through Service.save to an isolated
// migrated PostgreSQL database. The fixture and independent readback are outside
// all measured phases. No production job/checkpoint/approval is created.
func TestSyntheticSemesterPersistedPhases(t *testing.T) {
	if os.Getenv("TIMETABLE_PERF_PERSIST") != "1" {
		t.Skip("set TIMETABLE_PERF_PERSIST=1 and TEST_DATABASE_URL to measure isolated persistence")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("TEST_DATABASE_URL must point to an isolated test server with CREATE DATABASE privileges")
	}
	for _, groups := range []int{12, 96} {
		t.Run(fmt.Sprintf("%d-groups", groups), func(t *testing.T) {
			st := storetest.New(t)
			ctx := t.Context()
			_, cfg := syntheticSemesterFixture(t, groups)
			data := &seed.Dataset{
				Days: 6, PeriodsPerDay: 7,
				Buildings: []seed.Building{{Name: "Campus A"}, {Name: "Campus B"}},
				RoomTypes: []seed.RoomType{{Code: "seminar", Name: "Seminar"}},
			}
			for i := 1; i <= data.PeriodsPerDay; i++ {
				data.Periods = append(data.Periods, seed.Period{Number: i, Start: 480 + 90*(i-1), End: 560 + 90*(i-1)})
			}
			for i := 1; i <= 8; i++ {
				data.Disciplines = append(data.Disciplines, fmt.Sprintf("Discipline %d", i))
			}
			for i := 1; i <= max(groups/2, 8); i++ {
				label := fmt.Sprintf("Teacher %d", i)
				data.Teachers = append(data.Teachers, seed.Teacher{FullName: label, ShortName: label})
			}
			for i := 1; i <= max(groups/4, 4); i++ {
				data.Rooms = append(data.Rooms, seed.Room{Name: fmt.Sprintf("Room %d", i), Building: i % 2, Type: "seminar", Capacity: 32, SourceStatus: "available"})
			}
			for i := 0; i < groups; i++ {
				data.Groups = append(data.Groups, seed.Group{Name: fmt.Sprintf("Group %d", i+1), Size: 20, StudyForm: "full_time", CalendarKey: "synthetic", Course: i%4 + 1})
				for j := range data.Disciplines {
					data.Items = append(data.Items, seed.Item{
						Discipline: j, Kind: db.LessonKindSeminar, RoomType: "seminar",
						Teacher: (i + j*3) % len(data.Teachers), Audience: []seed.Member{{Group: i}},
						SemesterHours: 16 + 16*(j%2), Weekly: j % 2, Biweekly: 1 - j%2,
					})
				}
			}
			if _, err := seed.Load(ctx, st, data); err != nil {
				t.Fatal(err)
			}
			service := New(st)
			for trial, rng := range []uint64{77, 77, 197, 197} {
				var phases semesterPhaseMetrics
				start := time.Now()
				result, err := service.Generate(ctx, seed.Actor, Options{
					Semester: &cfg, Budget: 10 * time.Second, MaxSteps: 32, Parallelism: 1,
					Seed: rng, semesterMetrics: &phases,
				}, nil)
				total := time.Since(start)
				if err != nil {
					t.Fatal(err)
				}
				if phases.prepare <= 0 || phases.search <= 0 || phases.verify <= 0 || phases.persist <= 0 {
					t.Fatalf("expected all phase timers, got %+v", phases)
				}
				if result.ScheduleID <= 0 || result.Placed != groups*8 || result.MissingHours != 0 || result.HardViolations != 0 {
					t.Fatalf("unexpected generated result id=%d placed=%d missing=%d conflicts=%d", result.ScheduleID, result.Placed, result.MissingHours, result.HardViolations)
				}
				p, err := st.LoadProblem(ctx)
				if err != nil {
					t.Fatal(err)
				}
				saved, err := st.LoadSchedule(ctx, p, result.ScheduleID)
				if err != nil {
					t.Fatal(err)
				}
				if saved.Semester == nil {
					t.Fatalf("readback of schedule %d lost exact teaching dates", result.ScheduleID)
				}
				missing, _ := hard.MissingSemesterHours(saved)
				if placedCount(saved.Assignments()) != result.Placed ||
					hard.ConflictCount(hard.Check(saved, nil)) != 0 || missing != 0 {
					t.Fatalf("readback of schedule %d failed independent validation", result.ScheduleID)
				}
				t.Logf("trial=%d seed=%d groups=%d prepare=%s search=%s full_check=%s commit=%s generate_total=%s placed=%d penalty=%.2f steps=%d",
					trial+1, rng, groups, phases.prepare, phases.search, phases.verify, phases.persist,
					total, result.Placed, result.SoftPenalty, result.Steps)
			}
		})
	}
}
