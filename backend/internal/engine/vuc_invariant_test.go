package engine

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

func TestGroupVUCDayCannotBeOverriddenInAnyForm(t *testing.T) {
	in := smallInput()
	in.Groups[0].StudyForm, in.Groups[0].VUCDay = "full_time", "MO"
	in.Groups[1].StudyForm, in.Groups[1].VUCDay, in.Groups[1].CalendarKey = "part_time", "TH", "short"
	in.Groups = append(in.Groups,
		Group{ID: 30, Name: "Synthetic correspondence", StudyForm: "correspondence", VUCDay: "WE", Size: 15},
		Group{ID: 40, Name: "Synthetic without VUC", StudyForm: "full_time", Size: 15},
	)
	for i := range in.Lessons {
		in.Lessons[i].SemesterHours = 2
	}
	in.Lessons = append(in.Lessons,
		LessonInput{ID: 5, Item: 5, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "lecture", SemesterHours: 2,
			Audience: domain.Audience{domain.WholeGroup(30)}},
		LessonInput{ID: 6, Item: 6, Discipline: 1, Kind: "lecture", Teacher: 1, RoomType: "lecture", SemesterHours: 2,
			Audience: domain.Audience{domain.WholeGroup(40)}},
	)
	sem, err := BuildSemester(mustProblem(t, in), SemesterConfig{
		Weeks: []int{1, 2}, FirstCycle: "A", VUCUnassignedPolicy: VUCReviewUnassigned,
		GroupCalendars: map[string]calendar.GroupCalendar{
			"short": {Key: "short", StartDate: "2027-02-08", EndDate: "2027-02-14", Weeks: []int{2},
				WeekStarts: map[int]string{2: "2027-02-08"}, FirstCycle: "B", Confirmed: true},
		},
		Rules: []SlotRule{{Policy: "group-vuc-day", Exception: true, Days: []string{"MO", "WE", "TH"}, Periods: []uint8{1, 4}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		label  string
		lesson int
		day    domain.Day
		week   int
		allow  bool
	}{
		{"whole full-time", 1, domain.Monday, 1, false},
		{"subgroup full-time", 2, domain.Monday, 2, false},
		{"stream full-time", 0, domain.Monday, 2, false},
		{"stream part-time actual week", 0, domain.Thursday, 2, false},
		{"part-time other week has no VUC block", 0, domain.Thursday, 1, true},
		{"correspondence", 4, domain.Wednesday, 2, false},
		{"unrelated ordinary day", 1, domain.Tuesday, 2, true},
		{"group with no matched record", 5, domain.Monday, 2, true},
	} {
		t.Run(tt.label, func(t *testing.T) {
			for _, period := range []uint8{1, 4} {
				a := domainAssignment(tt.day, tt.week)
				a.Slot.Period = period
				if got := sem.Plans[tt.lesson].Allows(a); got != tt.allow {
					t.Fatalf("period %d allowed=%v, want %v", period, got, tt.allow)
				}
			}
		})
	}
}
