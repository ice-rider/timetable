package calendar

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestAvailableDatesAndCycle(t *testing.T) {
	c := GroupCalendar{StartDate: "2027-02-01", EndDate: "2027-02-21", Weeks: []int{1, 3}, WeekStarts: map[int]string{1: "2027-02-01", 3: "2027-02-15"}, FirstCycle: "B", ExcludedDates: []string{"2027-02-16"}}
	dates, err := c.AvailableDates()
	if err != nil {
		t.Fatal(err)
	}
	if len(dates) != 13 || slices.Contains(dates, "2027-02-08") || slices.Contains(dates, "2027-02-16") {
		t.Fatalf("unexpected dates: %v", dates)
	}
	if c.CanApprove() {
		t.Fatal("unconfirmed calendar approved")
	}
	if cycle, err := c.Cycle(3); err != nil || cycle != "A" {
		t.Fatalf("skipped week changed cycle: %q, %v", cycle, err)
	}
	c.Confirmed = true
	if !c.CanApprove() {
		t.Fatal("confirmed calendar rejected")
	}
}

func TestCalendarJSONContract(t *testing.T) {
	c := GroupCalendar{Key: "g", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "B", Confirmed: true}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var decoded GroupCalendar
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Key != c.Key || decoded.WeekStarts[1] != c.WeekStarts[1] || !decoded.Confirmed || decoded.FirstCycle != "B" {
		t.Fatalf("roundtrip lost calendar fields: %+v", decoded)
	}
}

func TestCommonDatesUsesActualDates(t *testing.T) {
	a := GroupCalendar{StartDate: "2027-02-01", EndDate: "2027-02-14", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A"}
	b := a
	b.WeekStarts = map[int]string{1: "2027-02-08"}
	_, err := CommonDates([]GroupCalendar{a, b})
	if err == nil || !strings.Contains(err.Error(), "no common teaching dates") {
		t.Fatalf("expected explanation, got %v", err)
	}
	b.WeekStarts = map[int]string{1: "2027-02-01"}
	b.ExcludedDates = []string{"2027-02-01"}
	dates, err := CommonDates([]GroupCalendar{a, b})
	if err != nil || len(dates) != 6 || slices.Contains(dates, "2027-02-01") {
		t.Fatalf("unexpected intersection %v, %v", dates, err)
	}
}

func TestModeIsExplicit(t *testing.T) {
	c := GroupCalendar{StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Mode = 12
	if err := c.Validate(); err == nil {
		t.Fatal("mode and weeks mismatch accepted")
	}
}
