package hard

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestSpringOnlinePEGroupRowsMayShareTheirSingleTeacher(t *testing.T) {
	in := engine.Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []engine.Building{{ID: 1, Name: "B"}},
		Rooms:     []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "gym", Capacity: 100}},
		Teachers:  []engine.TeacherInput{{ID: 1, Name: "PE teacher"}},
		Groups: []engine.Group{
			{ID: 1, Name: "B3-1", Course: 3, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20},
			{ID: 2, Name: "B3-2", Course: 3, StudyForm: "full_time", EducationLevel: "bachelor", Size: 20},
		},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Физическая культура и спорт"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "gym", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 1, Kind: "pe", Teacher: 1, RoomType: "gym", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(2)}},
		},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	semester, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A", SecondHalf: true})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = semester
	for i, plan := range semester.Plans {
		a := plan.Assignment(domain.Slot{Day: domain.Saturday, Period: 7}, engine.None, plan.Recurrence[0])
		if err := s.Set(int32(i), a); err != nil {
			t.Fatal(err)
		}
	}
	if issues := Check(s, nil); len(issues) != 0 {
		t.Fatalf("single concurrent online PE event produced conflicts: %+v", issues)
	}
}

func TestGroupVUCWeekdayIsHardConstraintForManualPlacements(t *testing.T) {
	in := engine.Input{
		Grid:        domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings:   []engine.Building{{ID: 1, Name: "B"}},
		Rooms:       []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lecture", Capacity: 30}},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Synthetic teacher"}},
		Groups:      []engine.Group{{ID: 1, Name: "Synthetic group", Size: 20, VUCDay: "MO", VUCDayNote: "Пн (synthetic)"}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Synthetic course"}},
		Lessons:     []engine.LessonInput{{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "lecture", SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}}},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	semester, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = semester
	plan := semester.Plans[0]
	blocked := plan.Assignment(domain.Slot{Day: domain.Monday, Period: 2}, 0, plan.Recurrence[0])
	if err := s.Set(0, blocked); err != nil {
		t.Fatal(err)
	}
	issues := Check(s, nil)
	if !slices.ContainsFunc(issues, func(issue Violation) bool { return issue.Rule == SemesterPlacement }) {
		t.Fatalf("manual placement on group VUC day passed hard.Check: %+v", issues)
	}

	legacy := engine.NewSchedule(p)
	blocked.Weeks = 0
	if err := legacy.Set(0, blocked); err != nil {
		t.Fatal(err)
	}
	issues = CheckInvolving(legacy, nil, 0)
	if !slices.ContainsFunc(issues, func(issue Violation) bool {
		return issue.Rule == H4Availability && issue.Kind == GroupResource
	}) {
		t.Fatalf("legacy draft edit on a recorded VUC day passed the hard check: %+v", issues)
	}
}

func TestOutstandingLessonIDsIgnoreInactiveExactWeekProjections(t *testing.T) {
	in := engine.Input{
		Grid:        domain.Grid{Days: 6, PeriodsPerDay: 4},
		Buildings:   []engine.Building{{ID: 1, Name: "B"}},
		Rooms:       []engine.RoomInput{{ID: 1, Name: "R", Building: 1, Type: "lab", Capacity: 30}},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Teacher"}},
		Groups:      []engine.Group{{ID: 1, Name: "Group", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "Course"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Sequence: 1, Discipline: 1, Kind: "lab", Teacher: 1, RoomType: "lab", SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 1, Sequence: 2, Discipline: 1, Kind: "lab", Teacher: 1, RoomType: "lab", SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
		},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	if got := OutstandingLessonIDs(s); !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("regular schedule outstanding IDs = %v", got)
	}
	s.Semester, err = engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	plan := s.Semester.Plans[0]
	slot := domain.Slot{Day: domain.Monday, Period: 1}
	if err := s.Set(0, plan.Assignment(slot, engine.None, plan.Recurrence[0])); err != nil {
		t.Fatal(err)
	}
	if got := OutstandingLessonIDs(s); !slices.Equal(got, []int64{1}) {
		t.Fatalf("missing room must count only active ID 1, got %v", got)
	}
	if hours, active := MissingSemesterHours(s); hours != 4 || active != 1 {
		t.Fatalf("roomless semester coverage = %d hours missing, %d active", hours, active)
	}
	if err := s.Set(0, plan.Assignment(slot, 0, plan.Recurrence[0])); err != nil {
		t.Fatal(err)
	}
	if got := OutstandingLessonIDs(s); len(got) != 0 {
		t.Fatalf("completed active plan has outstanding IDs: %v", got)
	}
	if issues := Check(s, nil); len(issues) != 0 {
		t.Fatalf("completed active plan has hard issues: %+v", issues)
	}
}

func TestSemesterCoverageDoesNotOffsetAnotherCourseWithSurplus(t *testing.T) {
	in := engine.Input{
		Grid:        domain.Grid{Days: 2, PeriodsPerDay: 1},
		Teachers:    []engine.TeacherInput{{ID: 1, Name: "Teacher"}},
		Groups:      []engine.Group{{ID: 1, Name: "Group", Size: 20}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "First"}, {ID: 2, Name: "Second"}},
		Lessons: []engine.LessonInput{
			{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, LocationKind: domain.Online, SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
			{ID: 2, Item: 2, Discipline: 2, Kind: "lecture", Teacher: 1, LocationKind: domain.Online, SemesterHours: 4, Audience: domain.Audience{domain.WholeGroup(1)}},
		},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	semester, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1, 2, 3}, FirstCycle: "A",
		CourseTerms: map[int64]engine.CourseTerm{
			1: {TeachingWeeks: 3, Confirmed: true, DraftSurplusHours: 2},
			2: {TeachingWeeks: 3, Confirmed: true},
		}})
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	s.Semester = semester
	plan := semester.Plans[0]
	if err := s.Set(0, plan.Assignment(domain.Slot{Day: domain.Monday, Period: 1}, engine.None, plan.Recurrence[0])); err != nil {
		t.Fatal(err)
	}
	if missing, surplus, active := SemesterWorkloadCoverage(s); missing != 4 || surplus != 2 || active != 2 || semester.PlannedSurplusHours != 2 {
		t.Fatalf("missing=%d surplus=%d active=%d planned surplus=%d", missing, surplus, active, semester.PlannedSurplusHours)
	}
	d := ExplainMissingHours(s, engine.LayerFullTime, true)
	if d.TotalHours != 4 || len(d.Items) != 1 || len(d.ByReason) != 1 || d.ByReason[0].MissingHours != 4 ||
		d.Items[0].Scope != "series" || d.Items[0].ItemID != 2 || d.Items[0].LessonID != 0 ||
		d.Items[0].Discipline != "Second" || d.Items[0].TeacherNames[0] != "Teacher" ||
		d.Items[0].AudienceMembers[0].Group != "Group" || d.Items[0].SourceStatus != "unknown" {
		t.Fatalf("unexpected diagnostic: %+v", d)
	}

}
