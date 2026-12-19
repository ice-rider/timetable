package calendar_test

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
)

func teachingDayFixture() calendar.GroupCalendar {
	return calendar.GroupCalendar{
		StartDate: "2027-02-02", EndDate: "2027-02-17", Weeks: []int{1, 2, 3, 5},
		WeekStarts:    map[int]string{1: "2027-02-01", 2: "2027-02-08", 3: "2027-02-15", 4: "2027-02-08", 5: "broken"},
		ExcludedDates: []string{"2027-02-10"},
	}
}

func TestHasTeachingDayActualDates(t *testing.T) {
	c := teachingDayFixture()
	for _, tc := range []struct {
		name      string
		week, day int
		want      bool
	}{
		{"before-term", 1, 0, false},
		{"first-day-inclusive", 1, 1, true},
		{"sunday-inclusive", 1, 6, true},
		{"earlier-than-exclusion", 2, 1, true},
		{"excluded-date", 2, 2, false},
		{"final-day-inclusive", 3, 2, true},
		{"after-term", 3, 3, false},
		{"not-a-teaching-week", 4, 1, false},
		{"invalid-date", 5, 1, false},
		{"missing-date", 6, 1, false},
		{"invalid-negative-day", 1, -1, false},
		{"invalid-upper-day", 1, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.HasTeachingDay(tc.week, tc.day); got != tc.want {
				t.Fatalf("HasTeachingDay(%d, %d)=%t, want %t", tc.week, tc.day, got, tc.want)
			}
		})
	}
}

func BenchmarkHasTeachingDay(b *testing.B) {
	c := teachingDayFixture()
	b.ReportAllocs()
	week, day, teachingDays := 1, 0, 0
	for b.Loop() {
		if c.HasTeachingDay(week, day) {
			teachingDays++
		}
		day++
		if day == 7 {
			day = 0
			week = week%3 + 1
		}
	}
	if teachingDays == 0 {
		b.Fatal("fixture did not include any teaching days")
	}
}
