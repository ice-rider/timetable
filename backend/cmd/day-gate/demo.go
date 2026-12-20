package main

import (
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func demoRequest() request {
	start := time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)
	weeks := []int{1, 2, 3, 4}
	cal := calendar.GroupCalendar{Key: "term", StartDate: start.Format(time.DateOnly), EndDate: start.AddDate(0, 0, 27).Format(time.DateOnly),
		Weeks: weeks, WeekStarts: map[int]string{}, FirstCycle: "A", Confirmed: true}
	for _, w := range weeks {
		cal.WeekStarts[w] = start.AddDate(0, 0, 7*(w-1)).Format(time.DateOnly)
	}
	q := request{
		Problem: engine.Input{Grid: domain.Grid{Days: 5, PeriodsPerDay: 6},
			Buildings:   []engine.Building{{ID: 1, Name: "Synthetic campus"}},
			Rooms:       []engine.RoomInput{{ID: 1, Name: "Synthetic room", Capacity: 32, Building: 1, Type: "lecture"}},
			Teachers:    []engine.TeacherInput{{ID: 1, Name: "Synthetic teacher"}},
			Groups:      []engine.Group{{ID: 1, Name: "Synthetic group", Size: 20, StudyForm: "full_time", EducationLevel: "bachelor", Course: 2, CalendarKey: "term", VUCDay: "MO"}},
			Disciplines: []engine.Discipline{{ID: 1, Name: "Synthetic subject"}}},
		Semester: engine.SemesterConfig{Weeks: weeks, FirstCycle: "A", CalendarWeekSubsets: true, RuleVersion: constraints.Current,
			GroupCalendars: map[string]calendar.GroupCalendar{"term": cal}},
	}
	for i := 1; i <= 4; i++ {
		id := domain.LessonID(i)
		q.Problem.Lessons = append(q.Problem.Lessons, engine.LessonInput{ID: id, Item: int64(i), Discipline: 1, Kind: "lecture", Teacher: 1,
			RoomType: "lecture", SemesterHours: 8, LocationKind: domain.PhysicalRoom, Audience: domain.Audience{domain.WholeGroup(1)}})
		x := placement{LessonID: id, RoomID: 1, Slot: domain.Slot{Day: domain.Tuesday, Period: uint8(i)}, Weeks: 15, Duration: 1, Pinned: i < 4}
		days := []string{"TU"}
		if i < 4 {
			q.Draft = append(q.Draft, x)
		} else {
			q.Candidates = append(q.Candidates, []placement{x})
			x.Slot.Day = domain.Wednesday
			q.Candidates = append(q.Candidates, []placement{x})
			days = append(days, "WE")
		}
		q.Semester.Rules = append(q.Semester.Rules, engine.SlotRule{Item: int64(i), Allow: true, Days: days, Periods: []uint8{uint8(i)}})
	}
	return q
}
