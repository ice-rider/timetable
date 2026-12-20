package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

func TestLabDoubleBlocksKeepSinglePairResidual(t *testing.T) {
	for _, hours := range []int{2, 4, 6, 10, 16, 30} {
		t.Run(fmt.Sprint(hours), func(t *testing.T) {
			occurrences := 1
			if hours > 2 && hours%4 == 2 {
				occurrences = hours/4 + 1
			}
			in := Input{
				Grid:        domain.Grid{Days: 5, PeriodsPerDay: 7},
				Buildings:   []Building{{ID: 1, Name: "B"}},
				Rooms:       []RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lab", Capacity: 30}},
				Teachers:    []TeacherInput{{ID: 1, Name: "T"}},
				Groups:      []Group{{ID: 1, Name: "G", Size: 20}},
				Disciplines: []Discipline{{ID: 1, Name: "D"}},
			}
			for i := 1; i <= occurrences; i++ {
				in.Lessons = append(in.Lessons, LessonInput{ID: domain.LessonID(i), Item: 1, Discipline: 1, Kind: "lab", Teacher: 1, Audience: domain.Audience{domain.WholeGroup(1)}, SemesterHours: hours, Sequence: i, RoomType: "lab"})
			}
			p, err := NewProblem(in)
			if err != nil {
				t.Fatal(err)
			}
			weeks := make([]int, 18)
			for i := range weeks {
				weeks[i] = i + 1
			}
			s, err := BuildSemester(p, SemesterConfig{Weeks: weeks, FirstCycle: "A"})
			if err != nil {
				t.Fatal(err)
			}
			total := 0
			var durations []uint8
			for _, plan := range s.Plans {
				total += plan.Hours
				if plan.Duration != 0 {
					durations = append(durations, plan.Duration)
				}
			}
			if total != hours {
				t.Fatalf("scheduled %d hours, want %d", total, hours)
			}
			if hours%4 == 2 && hours > 2 {
				if len(durations) != occurrences || durations[len(durations)-1] != 1 {
					t.Fatalf("residual pair must be the final single plan, got %v", durations)
				}
				if len(s.Series[1].Warnings) == 0 {
					t.Fatal("missing residual-pair warning")
				}
			} else if len(s.Series[1].Warnings) != 0 {
				t.Fatalf("unexpected warning: %v", s.Series[1].Warnings)
			}
		})
	}
}

func TestVUCDayRestrictsOnlyMilitaryPreparation(t *testing.T) {
	in := Input{
		Grid:        domain.Grid{Days: 5, PeriodsPerDay: 7},
		Buildings:   []Building{{ID: 1, Name: "B"}},
		Rooms:       []RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lecture", Capacity: 40}},
		Teachers:    []TeacherInput{{ID: 1, Name: "T"}},
		Groups:      []Group{{ID: 1, Name: "G", Size: 20}},
		Disciplines: []Discipline{{ID: 1, Name: "Основы военной подготовки"}, {ID: 2, Name: "Other"}},
		Lessons: []LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "lecture", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 2, Kind: "lecture", Teacher: 1, RoomType: "lecture", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
		},
	}
	p, err := NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	s, err := BuildSemester(p, SemesterConfig{Weeks: []int{1}, FirstCycle: "A", VUCDay: "MO"})
	if err != nil {
		t.Fatal(err)
	}
	monday := Assignment{Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: 1}, Room: 0, Weeks: 1}
	thursday := monday
	thursday.Slot.Day = domain.Thursday
	if !s.Plans[0].Allows(monday) || s.Plans[0].Allows(thursday) {
		t.Fatal("VUC course was not restricted to the selected Monday")
	}
	if !s.Plans[1].Allows(thursday) {
		t.Fatal("ordinary course was incorrectly restricted to the VUC day")
	}
}

func TestSpringPEIsOnlineOnlyForFullTimeThirdYearGroups(t *testing.T) {
	in := Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []Building{{ID: 1, Name: "B"}},
		Rooms:     []RoomInput{{ID: 1, Name: "R", Building: 1, Type: "shared", Capacity: 100}},
		Teachers:  []TeacherInput{{ID: 1, Name: "PE teacher"}},
		Groups: []Group{
			{ID: 1, Name: "B3", Course: 3, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20},
			{ID: 2, Name: "S3 part-time", Course: 3, StudyForm: "part_time", EducationLevel: "specialist", Size: 20},
			{ID: 3, Name: "B2", Course: 2, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20},
			{ID: 4, Name: "S3 missing row", Course: 3, StudyForm: "full_time", EducationLevel: "specialist", Size: 20},
		},
		Disciplines: []Discipline{{ID: 1, Name: "Физическая культура и спорт"}},
		Lessons: []LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "shared", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "shared", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(2)}},
			{ID: 3, Item: 3, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "shared", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(3)}},
		},
	}
	p, err := NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	semester, err := BuildSemester(p, SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A", SecondHalf: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, wantOnline := range []bool{true, false, false} {
		plan := semester.Plans[i]
		if (plan.EventKind == "pe_online") != wantOnline || (plan.LocationKind == domain.Online) != wantOnline {
			t.Errorf("group %d special PE plan = kind %q location %q, online=%v", i+1, plan.EventKind, plan.LocationKind, wantOnline)
		}
		if wantOnline && (len(plan.Rooms) != 0 || len(plan.Rules) == 0) {
			t.Errorf("online PE should need no room and have a Saturday period 7 rule: %+v", plan)
		}
	}
	if len(semester.Warnings) != 2 || !semester.ReviewRequired ||
		!strings.Contains(semester.Warnings[0], "S3 missing row") || !strings.Contains(semester.Warnings[1], "covers 1 of 2 teaching weeks") {
		t.Fatalf("missing-group warnings = %v, review required = %v", semester.Warnings, semester.ReviewRequired)
	}
	for i := range semester.Plans {
		if semester.Plans[i].Hours != 2 {
			t.Errorf("source hours double-counted for lesson %d: %d", i+1, semester.Plans[i].Hours)
		}
	}
}

func TestFirstYearFullTimeCuratorHourUsesMondayPeriodFive(t *testing.T) {
	in := Input{
		Grid:        domain.Grid{Days: 5, PeriodsPerDay: 7},
		Groups:      []Group{{ID: 1, Name: "B1", Course: 1, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20}},
		Disciplines: []Discipline{{ID: 1, Name: "Curator hour"}},
		Lessons: []LessonInput{{ID: 1, Item: 1, Discipline: 1, Kind: "curator", SemesterHours: 2,
			Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.SharedFacility}},
	}
	p, err := NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	semester, err := BuildSemester(p, SemesterConfig{Weeks: []int{1}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	plan := semester.Plans[0]
	if plan.EventKind != "curator" || !plan.Allows(Assignment{Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: 5}, Room: None, Weeks: 1}) ||
		plan.Allows(Assignment{Placed: true, Slot: domain.Slot{Day: domain.Tuesday, Period: 5}, Room: None, Weeks: 1}) {
		t.Fatalf("curator hour was not fixed to Monday period 5: %+v", plan)
	}
}

func TestShortSemesterRetainsRequiredDoubleBlockOccurrences(t *testing.T) {
	in := Input{
		Grid: domain.Grid{Days: 5, PeriodsPerDay: 7}, Buildings: []Building{{ID: 1, Name: "B"}}, Rooms: []RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lab", Capacity: 30}},
		Teachers: []TeacherInput{{ID: 1, Name: "T"}}, Groups: []Group{{ID: 1, Name: "G", Size: 20}}, Disciplines: []Discipline{{ID: 1, Name: "D"}},
	}
	for i := 1; i <= 2; i++ {
		in.Lessons = append(in.Lessons, LessonInput{ID: domain.LessonID(i), Item: 1, Discipline: 1, Kind: "lab", Teacher: 1, RoomType: "lab", SemesterHours: 64, Sequence: i, Audience: domain.Audience{domain.WholeGroup(1)}})
	}
	p, err := NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	weeks := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	s, err := BuildSemester(p, SemesterConfig{Weeks: weeks, FirstCycle: "A", CalendarWeekSubsets: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.Plans[0].Hours+s.Plans[1].Hours != 64 || s.Plans[1].Duration != 2 {
		t.Fatal("short semester discarded a required lab occurrence")
	}
}
