// Package calendar keeps explicit teaching dates separate from week numbering.
package calendar

import (
	"fmt"
	"slices"
	"time"
)

// GroupCalendar maps a group's teaching weeks to dates, excluding days when teaching is suspended.
type GroupCalendar struct {
	Key       string `json:"key"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Weeks     []int  `json:"weeks"`
	// WeekStarts maps each teaching week to its actual Monday. Week numbers alone
	// cannot establish whether two groups meet on the same dates.
	WeekStarts    map[int]string `json:"week_starts"`
	Mode          int            `json:"mode"`
	FirstCycle    string         `json:"first_cycle"`
	ExcludedDates []string       `json:"excluded_dates"`
	Confirmed     bool           `json:"confirmed"`
}

// Validate checks the term bounds, cycle, teaching weeks, week starts and exclusions.
func (c GroupCalendar) Validate() error {
	start, err := time.Parse(time.DateOnly, c.StartDate)
	if err != nil {
		return fmt.Errorf("invalid start date: %w", err)
	}
	end, err := time.Parse(time.DateOnly, c.EndDate)
	if err != nil || end.Before(start) {
		return fmt.Errorf("invalid end date")
	}
	if c.FirstCycle != "A" && c.FirstCycle != "B" {
		return fmt.Errorf("first cycle must be A or B")
	}
	if len(c.Weeks) == 0 || !slices.IsSorted(c.Weeks) {
		return fmt.Errorf("teaching weeks must be sorted")
	}
	for i, w := range c.Weeks {
		if w < 1 || w > 52 || i > 0 && w == c.Weeks[i-1] {
			return fmt.Errorf("invalid teaching week")
		}
	}
	if c.Mode != 0 && c.Mode != 8 && c.Mode != 12 && c.Mode != 16 {
		return fmt.Errorf("teaching mode must be 8, 12 or 16 weeks")
	}
	if c.Mode != 0 && len(c.Weeks) != c.Mode {
		return fmt.Errorf("teaching mode and week count differ")
	}
	if len(c.WeekStarts) != len(c.Weeks) {
		return fmt.Errorf("each teaching week needs an explicit start date")
	}
	seen := map[string]bool{}
	previous := time.Time{}
	for _, week := range c.Weeks {
		value, ok := c.WeekStarts[week]
		date, err := time.Parse(time.DateOnly, value)
		if !ok || err != nil || date.Weekday() != time.Monday || date.AddDate(0, 0, 6).Before(start) || date.After(end) || seen[value] || !previous.IsZero() && !date.After(previous) {
			return fmt.Errorf("invalid start date for teaching week %d", week)
		}
		seen[value] = true
		previous = date
	}
	for _, value := range c.ExcludedDates {
		date, err := time.Parse(time.DateOnly, value)
		if err != nil || date.Before(start) || date.After(end) {
			return fmt.Errorf("invalid excluded date")
		}
	}
	return nil
}

// AvailableDates returns actual teaching dates, excluding holidays and other
// group exceptions. The caller decides which weekdays a particular lesson uses.
func (c GroupCalendar) AvailableDates() ([]string, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	start, _ := time.Parse(time.DateOnly, c.StartDate)
	end, _ := time.Parse(time.DateOnly, c.EndDate)
	excluded := map[string]bool{}
	for _, date := range c.ExcludedDates {
		excluded[date] = true
	}
	var dates []string
	for _, week := range c.Weeks {
		monday, _ := time.Parse(time.DateOnly, c.WeekStarts[week])
		for day := range 7 {
			date := monday.AddDate(0, 0, day)
			key := date.Format(time.DateOnly)
			if !date.Before(start) && !date.After(end) && !excluded[key] {
				dates = append(dates, key)
			}
		}
	}
	slices.Sort(dates)
	return dates, nil
}

// CommonDates is the actual availability of every group in a shared lesson.
func CommonDates(calendars []GroupCalendar) ([]string, error) {
	if len(calendars) == 0 {
		return nil, fmt.Errorf("no group calendars")
	}
	common, err := calendars[0].AvailableDates()
	if err != nil {
		return nil, err
	}
	for _, c := range calendars[1:] {
		dates, err := c.AvailableDates()
		if err != nil {
			return nil, err
		}
		common = slices.DeleteFunc(common, func(date string) bool { return !slices.Contains(dates, date) })
	}
	if len(common) == 0 {
		return nil, fmt.Errorf("groups have no common teaching dates; check week starts and exclusions")
	}
	return common, nil
}

// CanApprove reports whether the calendar has been confirmed and passes validation.
func (c GroupCalendar) CanApprove() bool { return c.Confirmed && c.Validate() == nil }

// HasTeachingDay checks an actual date for one numbered teaching week.
func (c GroupCalendar) HasTeachingDay(week int, day int) bool {
	if day < 0 || day > 6 || !slices.Contains(c.Weeks, week) {
		return false
	}
	monday, err := time.Parse(time.DateOnly, c.WeekStarts[week])
	if err != nil {
		return false
	}
	// Keep the ISO date in a stack buffer: candidate generation and move
	// validation call this for each week of each candidate assignment.
	var dateBuf [len(time.DateOnly)]byte
	date := string(monday.AddDate(0, 0, day).AppendFormat(dateBuf[:0], time.DateOnly))
	return date >= c.StartDate && date <= c.EndDate && !slices.Contains(c.ExcludedDates, date)
}

// Cycle returns the A/B phase by teaching-week order, including skipped weeks.
func (c GroupCalendar) Cycle(week int) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	index := slices.Index(c.Weeks, week)
	if index < 0 {
		return "", fmt.Errorf("week %d is not a teaching week", week)
	}
	if index%2 == 0 {
		return c.FirstCycle, nil
	}
	if c.FirstCycle == "A" {
		return "B", nil
	}
	return "A", nil
}

// CommonWeeks returns the weeks available to every group in a shared lesson.
func CommonWeeks(calendars []GroupCalendar) ([]int, error) {
	if len(calendars) == 0 {
		return nil, fmt.Errorf("no group calendars")
	}
	for _, c := range calendars {
		if err := c.Validate(); err != nil {
			return nil, err
		}
	}
	common := slices.Clone(calendars[0].Weeks)
	for _, c := range calendars[1:] {
		common = slices.DeleteFunc(common, func(w int) bool { return !slices.Contains(c.Weeks, w) })
	}
	if len(common) == 0 {
		return nil, fmt.Errorf("groups have no common teaching weeks")
	}
	return common, nil
}
