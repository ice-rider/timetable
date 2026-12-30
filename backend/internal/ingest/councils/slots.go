// Package councils maps reviewed council meeting times to teacher unavailability.
package councils

import (
	"errors"
	"slices"
	"time"
)

// Period is a teaching pair's half-open interval, in minutes after midnight.
type Period struct {
	Number uint8
	Start  int
	End    int
}

// Meeting describes a one-time meeting or a monthly weekday recurrence.
// With neither an interval nor selected periods, it blocks all teaching periods that day.
type Meeting struct {
	Date         string
	Weekday      time.Weekday
	WeeksOfMonth []int
	Periods      []uint8
	Start        int
	End          int
}

// Slot identifies a teaching period blocked by a council meeting on a specific date.
type Slot struct {
	Date   string
	Period uint8
}

// Slots returns only dates in the supplied teaching calendar. A partial overlap
// blocks the entire pair. Intervals touching only at a boundary do not overlap.
func Slots(meeting Meeting, dates []time.Time, periods []Period) ([]Slot, error) {
	hasInterval := meeting.Start != 0 || meeting.End != 0
	if hasInterval && (len(meeting.Periods) != 0 || meeting.Start < 0 || meeting.End > 1440 || meeting.Start >= meeting.End) {
		return nil, errors.New("invalid meeting interval")
	}
	for _, period := range meeting.Periods {
		if !slices.ContainsFunc(periods, func(p Period) bool { return p.Number == period }) {
			return nil, errors.New("meeting references an unknown teaching period")
		}
	}
	if meeting.Date != "" {
		if _, err := time.Parse(time.DateOnly, meeting.Date); err != nil {
			return nil, errors.New("invalid meeting date")
		}
	} else {
		if meeting.Weekday < time.Sunday || meeting.Weekday > time.Saturday {
			return nil, errors.New("invalid meeting weekday")
		}
		for _, week := range meeting.WeeksOfMonth {
			if week < 1 || week > 5 {
				return nil, errors.New("invalid week of month")
			}
		}
	}
	var slots []Slot
	for _, date := range dates {
		key := date.Format(time.DateOnly)
		if meeting.Date != "" {
			if key != meeting.Date {
				continue
			}
		} else if date.Weekday() != meeting.Weekday ||
			len(meeting.WeeksOfMonth) > 0 && !slices.Contains(meeting.WeeksOfMonth, (date.Day()-1)/7+1) {
			continue
		}
		for _, period := range periods {
			if !hasInterval && (len(meeting.Periods) == 0 || slices.Contains(meeting.Periods, period.Number)) ||
				hasInterval && meeting.Start < period.End && period.Start < meeting.End {
				slots = append(slots, Slot{Date: key, Period: period.Number})
			}
		}
	}
	return slots, nil
}
