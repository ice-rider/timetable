package api

import (
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
)

func TestGroupCalendarCRUDAndConfirmation(t *testing.T) {
	a := newTestAPI(t)
	c := calendar.GroupCalendar{Key: "synthetic", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A"}
	path := "/api/group-calendars/synthetic"
	a.expectErr(http.StatusNotFound, "not_found", http.MethodGet, path, nil)
	var saved calendar.GroupCalendar
	a.must(http.StatusOK, http.MethodPut, path, c).decode(t, &saved)
	if saved.Confirmed {
		t.Fatal("new calendar was confirmed implicitly")
	}
	a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &saved)
	if saved.WeekStarts[1] != "2027-02-01" {
		t.Fatalf("stored week starts: %+v", saved)
	}
	a.expectErr(http.StatusUnprocessableEntity, "validation_failed", http.MethodPut, path, map[string]any{"key": "synthetic", "start_date": "2027-02-01", "end_date": "2027-02-07", "weeks": []int{1}, "week_starts": map[string]string{"1": "2027-02-02"}, "first_cycle": "A", "confirmed": true})
	c.Confirmed = true
	a.must(http.StatusOK, http.MethodPut, path, c).decode(t, &saved)
	if !saved.Confirmed {
		t.Fatal("confirmation was not stored")
	}
	var listed []calendar.GroupCalendar
	a.must(http.StatusOK, http.MethodGet, "/api/group-calendars", nil).decode(t, &listed)
	if len(listed) != 1 || listed[0].Key != c.Key || !listed[0].Confirmed {
		t.Fatalf("calendar list: %+v", listed)
	}
	if got := a.call(a.student, http.MethodPut, path, c); got.code != http.StatusForbidden {
		t.Fatalf("student PUT status %d", got.code)
	}
}
