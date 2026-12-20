package generation

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
)

func TestFirstDraftCoursePriorityRespectsHardSlotsAndInheritedPin(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		blockSecond, inherit bool
		want                 uint8
	}{
		{"early_pair", false, false, 2},
		{"fallback_after_teacher_block", true, false, 3},
		{"inherited_v1", false, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teachers := []engine.TeacherInput{{ID: 1, Name: "T"}}
			if tc.blockSecond {
				teachers[0].Avail = []engine.SlotAvailability{{Slot: domain.Slot{Day: domain.Tuesday, Period: 2}, Status: engine.Unavailable}}
			}
			p, err := engine.NewProblem(engine.Input{
				Grid:        domain.Grid{Days: 2, PeriodsPerDay: 4},
				Buildings:   []engine.Building{{ID: 1, Name: "B"}},
				Rooms:       []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lab", Capacity: 25}},
				Teachers:    teachers,
				Groups:      []engine.Group{{ID: 1, Name: "Year 2", Size: 20, Course: 2, StudyForm: "full_time", EducationLevel: "bachelor", CalendarKey: "confirmed", VUCDay: "MO"}},
				Disciplines: []engine.Discipline{{ID: 1, Name: "Single"}, {ID: 2, Name: "Laboratory"}},
				Lessons: []engine.LessonInput{
					{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "lab", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
					{ID: 2, Item: 2, Discipline: 2, Kind: "lab", Teacher: 1, RoomType: "lab", SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cfg := engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A", ExactStudyPeriod: true, RuleVersion: constraints.Current,
				GroupCalendars: map[string]calendar.GroupCalendar{"confirmed": {Key: "confirmed", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A", Confirmed: true}},
				Rules:          []engine.SlotRule{{Item: 1, Days: []string{"TU"}, Periods: []uint8{1}, Allow: true}},
			}
			c, err := compiler.Compile(t.Context(), p, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(c.EmptyDomains) != 0 || !c.Semester.CalendarsConfirmed(p) {
				t.Fatal("fixture has no confirmed feasible domains")
			}
			for _, task := range c.Tasks {
				for _, option := range task.Options {
					if option.Assignments[0].Slot.Day == domain.Monday {
						t.Fatal("VUC day leaked into candidate domain")
					}
				}
			}
			opt := Options{MaxSteps: 1}
			var pinned engine.Assignment
			if tc.inherit {
				plan := c.Semester.Plans[0]
				pinned = plan.Assignment(domain.Slot{Day: domain.Tuesday, Period: 1}, 0, plan.Recurrence[0])
				pinned.Pinned = true
				opt.InitialAssignments = []engine.Assignment{pinned, {}}
			}
			withoutTime := soft.DefaultWeights()
			withoutTime[soft.StudyPeriod] = 0
			unweighted := opt
			unweighted.Weights = &withoutTime
			legacy := *c.Semester
			legacy.Config.ExactStudyPeriod = false
			for seed := uint64(1); seed <= 16; seed++ {
				disabled := semesterWorker(t.Context(), p, c.Semester, c.Tasks, unweighted, seed, false, nil)
				original := semesterWorker(t.Context(), p, &legacy, c.Tasks, unweighted, seed, false, nil)
				if !slices.Equal(disabled.s.Assignments(), original.s.Assignments()) {
					t.Fatalf("seed %d: zero weight changed the legacy traversal", seed)
				}
			}
			for seed := uint64(1); seed <= 16; seed++ {
				best := semesterWorker(t.Context(), p, c.Semester, c.Tasks, opt, seed, false, nil)
				first, lab := best.s.Assignment(0), best.s.Assignment(1)
				if !first.Placed || first.Slot.Day != domain.Tuesday || first.Slot.Period != 1 {
					t.Fatalf("seed %d lost the singleton: %+v", seed, first)
				}
				if tc.inherit && first != pinned {
					t.Fatalf("seed %d changed an inherited pin: %+v", seed, first)
				}
				if !lab.Placed || lab.Slot.Day != domain.Tuesday || lab.Slot.Period != tc.want || lab.Length() != 2 || lab.Room != 0 {
					t.Fatalf("seed %d lab = %+v; want Tuesday periods %d–%d", seed, lab, tc.want, tc.want+1)
				}
				if issues := hard.Check(best.s, nil); len(issues) != 0 {
					t.Fatalf("seed %d hard violations: %v", seed, issues)
				}
				if missing, active := hard.MissingSemesterHours(best.s); missing != 0 || active != 2 {
					t.Fatalf("seed %d missing=%d active=%d", seed, missing, active)
				}
			}
		})
	}
}

// Use the same form filter and lesson-ID inheritance as a V1→V2→V3 run.
// Later forms compete for the same periods, teacher and physical room.
func TestFirstDraftPinnedV1PassesThroughV2AndV3(t *testing.T) {
	input := engine.Input{
		Grid:        domain.Grid{Days: 5, PeriodsPerDay: 7},
		Buildings:   []engine.Building{{ID: 1, Name: "B"}},
		Rooms:       []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lecture", Capacity: 30}},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Shared teacher"}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Ordinary synthetic subject"}},
	}
	for i, form := range []string{"full_time", "part_time", "correspondence"} {
		id := i + 1
		input.Groups = append(input.Groups, engine.Group{ID: domain.GroupID(id), Name: form, Size: 20, StudyForm: form, EducationLevel: "bachelor", Course: 2})
		input.Lessons = append(input.Lessons, engine.LessonInput{
			ID: domain.LessonID(id), Item: int64(id), Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "lecture",
			SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(domain.GroupID(id))},
		})
	}
	p, err := engine.NewProblem(input)
	if err != nil {
		t.Fatal(err)
	}
	cfg := engine.SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A", ExactStudyPeriod: true, RuleVersion: constraints.Current}
	parent := make(map[domain.LessonID]engine.Assignment)
	var pin engine.Assignment
	for i, layer := range []engine.StudyFormLayer{engine.LayerFullTime, engine.LayerFullTimeAndPartTime, engine.LayerAllForms} {
		forms, err := layer.Forms()
		if err != nil {
			t.Fatal(err)
		}
		problem, err := engine.FilterStudyForms(p, forms...)
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := compiler.Compile(t.Context(), problem, engine.FilterSemesterConfig(cfg, problem))
		if err != nil {
			t.Fatal(err)
		}
		inherited := make([]engine.Assignment, len(problem.Lessons))
		for j, lesson := range problem.Lessons {
			inherited[j] = parent[lesson.ID]
		}
		best := semesterWorker(t.Context(), problem, compiled.Semester, compiled.Tasks,
			Options{MaxSteps: 8, InitialAssignments: inherited}, 17, false, nil)
		if best.missing != 0 || best.hardViolations != 0 || placedCount(best.s.Assignments()) != i+1 || best.changeCost != 0 {
			t.Fatalf("layer %s: missing=%d violations=%d placed=%d parent change=%g", layer, best.missing, best.hardViolations, placedCount(best.s.Assignments()), best.changeCost)
		}
		for j, lesson := range problem.Lessons {
			parent[lesson.ID] = best.s.Assignment(int32(j))
		}
		if i == 0 {
			pin = parent[1]
			pin.Pinned = true
			parent[1] = pin
		} else if parent[1] != pin {
			t.Fatalf("layer %s modified a V1 pin: got %+v want %+v", layer, parent[1], pin)
		}
	}
}
