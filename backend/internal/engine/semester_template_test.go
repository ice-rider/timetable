package engine

import (
	"fmt"
	"math/bits"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

func TestTwoWeekSeedPreservesLoadAndStartsFromCalendar(t *testing.T) {
	for _, duration := range []int{12, 16} {
		for _, meetings := range []int{8, 12, 24} {
			t.Run(fmt.Sprintf("%d weeks/%d meetings", duration, meetings), func(t *testing.T) {
				in := smallInput()
				in.Groups = in.Groups[:1]
				in.Groups[0].CalendarKey = "semester"
				first := LessonInput{ID: 1, Item: 1, Discipline: in.Disciplines[0].ID, Kind: "lecture",
					Teacher: in.Teachers[0].ID, RoomType: "lecture", SemesterHours: meetings * 2, Sequence: 1,
					Audience: domain.Audience{domain.WholeGroup(in.Groups[0].ID)}}
				next := first
				next.ID, next.Sequence = 2, 2
				in.Lessons = []LessonInput{first, next}
				p := mustProblem(t, in)
				start := time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)
				cal := calendar.GroupCalendar{Key: "semester", FirstCycle: "B", Confirmed: true, Mode: duration,
					StartDate: start.Format(time.DateOnly), EndDate: start.AddDate(0, 0, duration*7-1).Format(time.DateOnly),
					WeekStarts: map[int]string{}}
				for week := 1; week <= duration; week++ {
					cal.Weeks = append(cal.Weeks, week)
					cal.WeekStarts[week] = start.AddDate(0, 0, (week-1)*7).Format(time.DateOnly)
				}
				cfg := SemesterConfig{Weeks: cal.Weeks, FirstCycle: cal.FirstCycle, CalendarWeekSubsets: true, TwoWeekTemplate: true,
					GroupCalendars: map[string]calendar.GroupCalendar{cal.Key: cal}}
				s, err := BuildSemester(p, cfg)
				if err != nil {
					t.Fatal(err)
				}
				primary, residual := min(meetings, duration), max(0, meetings-duration)
				for index, want := range []int{primary, residual} {
					plan := s.Plans[index]
					if plan.Hours != want*2 || (len(plan.Recurrence) == 0) != (want == 0) {
						t.Fatalf("plan %d should represent %d meetings: %+v", index, want, plan)
					}
					for _, rec := range plan.Recurrence {
						if bits.OnesCount64(rec.Weeks) != want || rec.Weeks&^s.Mask != 0 {
							t.Fatalf("plan %d has invalid dates or changed meeting count: %b", index, rec.Weeks)
						}
						if want >= len(s.Cycles) {
							for _, cycle := range s.Cycles {
								if rec.Weeks&cycle == 0 {
									t.Fatalf("plan %d skipped a teaching cycle: %b", index, rec.Weeks)
								}
							}
						}
					}
				}
				if duration == 16 && meetings == 8 {
					a := s.Plans[0].Recurrence
					if len(a) != 2 || a[0].Parity != domain.EvenWeek || a[1].Parity != domain.OddWeek || a[0].Weeks&a[1].Weeks != 0 {
						t.Fatalf("first phase B was not reflected in both candidate templates: %+v", a)
					}
				}

				// Historic snapshots and unconfirmed calendars keep the original
				// exact projection rather than pretending the course is confirmed.
				if duration == 16 && meetings == 24 {
					cfg.CourseTermsEnabled = true
					draft, err := BuildSemester(p, cfg)
					if err != nil {
						t.Fatal(err)
					}
					if len(draft.CourseTerms) != 1 || !draft.CourseTerms[0].Assumed ||
						draft.CourseTerms[0].TeachingWeeks != 12 || !draft.ReviewRequired ||
						draft.Plans[0].Hours != 24 || draft.Plans[1].Hours != 24 {
						t.Fatalf("unknown course duration was not a 12-week draft: %+v", draft.CourseTerms)
					}
					cfg.CourseTerms = map[int64]CourseTerm{1: {StartWeek: 3, TeachingWeeks: 10, Confirmed: true}}
					short, err := BuildSemester(p, cfg)
					if err != nil {
						t.Fatal(err)
					}
					if short.CourseTerms[0].AvailableWeeks != 10 || short.CourseTerms[0].RequiredHours != 48 ||
						short.CourseTerms[0].PlannedHours != 40 || !short.ReviewRequired {
						t.Fatalf("short course must report its actual capacity: %+v", short.CourseTerms)
					}
					for _, plan := range short.Plans {
						for _, r := range plan.Recurrence {
							if r.Weeks&^uint64(0xffc) != 0 {
								t.Fatalf("course escaped its explicit weeks 3-12: %b", r.Weeks)
							}
						}
					}
					cfg.CourseTermsEnabled = false
					cfg.CourseTerms = nil
				}
				cfg.TwoWeekTemplate = false
				legacy, err := BuildSemester(p, cfg)
				if err != nil {
					t.Fatal(err)
				}
				if legacy.Plans[0].Hours != meetings || legacy.Plans[1].Hours != meetings {
					t.Fatalf("legacy occurrence shape changed: %+v", legacy.Plans)
				}
				cfg.TwoWeekTemplate = true
				cal.Confirmed = false
				cfg.GroupCalendars[cal.Key] = cal
				draft, err := BuildSemester(p, cfg)
				if err != nil {
					t.Fatal(err)
				}
				if draft.CalendarsConfirmed(p) || draft.Plans[0].Hours != legacy.Plans[0].Hours {
					t.Fatal("an unconfirmed calendar cannot enable the template or be approved")
				}
			})
		}
	}
}

func TestTwoWeekSeedSkipsFullyExcludedTeachingWeek(t *testing.T) {
	in := smallInput()
	in.Groups = in.Groups[:1]
	in.Groups[0].CalendarKey = "holiday"
	in.Lessons = []LessonInput{{ID: 1, Item: 1, Discipline: in.Disciplines[0].ID, Kind: "lecture",
		Teacher: in.Teachers[0].ID, RoomType: "lecture", SemesterHours: 16,
		Audience: domain.Audience{domain.WholeGroup(in.Groups[0].ID)}}}
	p := mustProblem(t, in)
	start := time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)
	cal := calendar.GroupCalendar{Key: "holiday", FirstCycle: "A", Confirmed: true, Mode: 12,
		StartDate: start.Format(time.DateOnly), EndDate: start.AddDate(0, 0, 83).Format(time.DateOnly),
		WeekStarts: map[int]string{}}
	for week := 1; week <= 12; week++ {
		cal.Weeks = append(cal.Weeks, week)
		cal.WeekStarts[week] = start.AddDate(0, 0, (week-1)*7).Format(time.DateOnly)
	}
	for day := range 7 {
		cal.ExcludedDates = append(cal.ExcludedDates, start.AddDate(0, 0, 7+day).Format(time.DateOnly))
	}
	s, err := BuildSemester(p, SemesterConfig{Weeks: cal.Weeks, FirstCycle: "A", CalendarWeekSubsets: true, TwoWeekTemplate: true,
		GroupCalendars: map[string]calendar.GroupCalendar{cal.Key: cal}})
	if err != nil {
		t.Fatal(err)
	}
	if !s.CalendarsConfirmed(p) {
		t.Fatal("explicit holiday must not invalidate an otherwise confirmed calendar")
	}
	for _, rec := range s.Plans[0].Recurrence {
		if rec.Weeks&2 != 0 || bits.OnesCount64(rec.Weeks) != 8 {
			t.Fatalf("excluded week present or hours lost in %b", rec.Weeks)
		}
	}
}

func TestReservedOccurrenceRequiresAnExplicitSurplusBeyondBaseCapacity(t *testing.T) {
	in := smallInput()
	first := in.Lessons[0]
	first.SemesterHours, first.Sequence = 4, 1
	first.Kind = "lecture"
	extra := first
	extra.ID, extra.Sequence, extra.DraftReserve = first.ID+100, 2, true
	in.Lessons = []LessonInput{first, extra}
	p := mustProblem(t, in)
	cfg := SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A"}
	without, err := BuildSemester(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if without.Plans[0].Hours != 4 || without.Plans[1].Duration != 0 || without.PlannedSurplusHours != 0 {
		t.Fatal("reserve changed the ordinary load")
	}
	cfg.CourseTerms = map[int64]CourseTerm{first.Item: {TeachingWeeks: 2, Confirmed: true, DraftSurplusHours: 2}}
	with, err := BuildSemester(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if with.Plans[0].Hours != 4 || with.Plans[1].Hours != 2 || with.Plans[1].OccurrenceID != extra.ID || with.PlannedSurplusHours != 2 {
		t.Fatalf("reserve was not activated using its stable ID: %+v", with.Plans)
	}
	s := NewSchedule(p)
	s.Semester = without
	a := with.Plans[1].Assignment(domain.Slot{Day: domain.Tuesday, Period: 1}, 0, with.Plans[1].Recurrence[0])
	if err := s.CanSet(1, a); err == nil {
		t.Fatal("an inactive draft reserve accepted a placement in an ordinary schedule")
	}
}

func TestIndependentDoubleLabDurationDoesNotPermitSurplus(t *testing.T) {
	in := smallInput()
	first := in.Lessons[0]
	first.Kind, first.SemesterHours = "lab", 8
	in.Lessons = []LessonInput{first}
	p := mustProblem(t, in)
	cfg := SemesterConfig{Weeks: []int{1, 2, 3, 4}, FirstCycle: "A",
		CourseTerms: map[int64]CourseTerm{first.Item: {StartWeek: 3, TeachingWeeks: 2, Confirmed: true}}}
	semester, err := BuildSemester(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	plan := semester.Plans[0]
	if plan.Duration != 2 || plan.Hours != 8 || len(plan.Recurrence) != 1 || plan.Recurrence[0].Weeks != 12 {
		t.Fatalf("invalid independent double-lab duration: %+v", plan)
	}
	cfg.CourseTerms[first.Item] = CourseTerm{StartWeek: 3, TeachingWeeks: 2, Confirmed: true, DraftSurplusHours: 2}
	if _, err := BuildSemester(p, cfg); err == nil {
		t.Fatal("unsupported lab surplus accepted")
	}
}
