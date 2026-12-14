package councils

import (
	"slices"
	"testing"
	"time"
)

func TestSlotsUseExactDatesAndPartialOverlap(t *testing.T) {
	var days []time.Time
	for _, name := range []string{"2027-03-03", "2027-03-10", "2027-03-17", "2027-04-14"} {
		date, err := time.Parse(time.DateOnly, name)
		if err != nil {
			t.Fatal(err)
		}
		days = append(days, date)
	}
	periods := []Period{{1, 480, 570}, {2, 580, 670}, {3, 680, 770}}
	got, err := Slots(Meeting{Weekday: time.Wednesday, WeeksOfMonth: []int{2}, Start: 565, End: 670}, days, periods)
	want := []Slot{{"2027-03-10", 1}, {"2027-03-10", 2}, {"2027-04-14", 1}, {"2027-04-14", 2}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("slots = %+v, err = %v", got, err)
	}
	got, err = Slots(Meeting{Date: "2027-03-17", Start: 570, End: 580}, days, periods)
	if err != nil || len(got) != 0 {
		t.Fatalf("boundary-only meeting: %+v, err = %v", got, err)
	}
	got, err = Slots(Meeting{Date: "2027-03-17", Start: 579, End: 581}, days, periods)
	if err != nil || !slices.Equal(got, []Slot{{"2027-03-17", 2}}) {
		t.Fatalf("exact meeting: %+v, err = %v", got, err)
	}
}

func TestSlotsBlockWholeDayOrSelectedPeriods(t *testing.T) {
	date := time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC)
	dates := []time.Time{date, date.AddDate(0, 0, 1)}
	periods := []Period{{1, 480, 570}, {2, 580, 670}, {3, 680, 770}}
	meeting := Meeting{Date: "2027-03-10"}
	got, err := Slots(meeting, dates, periods)
	want := []Slot{{"2027-03-10", 1}, {"2027-03-10", 2}, {"2027-03-10", 3}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("whole day = %v, err = %v", got, err)
	}
	meeting.Periods = []uint8{2}
	got, err = Slots(meeting, dates, periods)
	if err != nil || !slices.Equal(got, want[1:2]) {
		t.Fatalf("selected period = %v, err = %v", got, err)
	}
	meeting.Periods = []uint8{4}
	if _, err := Slots(meeting, dates, periods); err == nil {
		t.Fatal("accepted a period outside the teaching grid")
	}
}
