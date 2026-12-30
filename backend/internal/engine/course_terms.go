package engine

import (
	"fmt"
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

const assumedCourseWeeks = 12

// CourseTerm identifies a curriculum series' window on the shared academic
// week axis, independently of its audience's teaching calendar. StartWeek=0
// means the first common teaching week. DraftSurplusHours is an explicit
// planning request, never extra hours inferred from a recurring pattern.
type CourseTerm struct {
	StartWeek         int  `json:"start_week,omitempty"`
	TeachingWeeks     int  `json:"teaching_weeks"`
	Confirmed         bool `json:"confirmed"`
	DraftSurplusHours int  `json:"draft_surplus_hours,omitempty"`
}

// CourseTermSummary compares required and planned hours for a curriculum item over its available weeks.
type CourseTermSummary struct {
	CourseTerm
	ItemID         int64 `json:"item_id"`
	Assumed        bool  `json:"assumed"`
	AvailableWeeks int   `json:"available_weeks"`
	RequiredHours  int   `json:"required_hours"`
	PlannedHours   int   `json:"planned_hours"`
}

// CourseTermEditable identifies series which support an independent course
// window. The compiler additionally rejects per-scenario fixed events. A lab
// has no draft surplus path, and 16-hour labs may form an alternating pair.
func CourseTermEditable(kind, discipline string, semesterHours int) bool {
	if semesterHours <= 0 || semesterHours%2 != 0 || kind == "curator" ||
		domain.IsVUCDiscipline(discipline) || isPhysicalEducation(discipline) {
		return false
	}
	switch kind {
	case "lecture", "seminar":
		return true
	case "lab":
		return semesterHours%4 == 0 && semesterHours != 16
	default:
		return false
	}
}

func appliesCourseHypothesis(p *Problem, cfg SemesterConfig, l Lesson) bool {
	// Apply the new default to the ordinary series lengths covered by the
	// current roadmap; short demo calendars and other series stay unchanged.
	if l.SemesterHours != 16 && l.SemesterHours != 24 && l.SemesterHours != 48 {
		return false
	}
	if len(l.Units) == 0 {
		return false
	}
	for _, unit := range l.Units {
		cal, ok := cfg.GroupCalendars[p.Groups[p.Units[unit].Group].CalendarKey]
		if !ok || (len(cal.Weeks) != 12 && len(cal.Weeks) != 16) {
			return false
		}
	}
	return true
}

func (s *Semester) courseWindow(item int64, common []int, term CourseTerm, explicit bool, required, blockHours, occurrences, reserved int) ([]int, *CourseTermSummary, int, error) {
	if !explicit {
		term = CourseTerm{TeachingWeeks: assumedCourseWeeks}
	}
	if term.TeachingWeeks < 1 || term.TeachingWeeks > 52 ||
		term.DraftSurplusHours < 0 || term.DraftSurplusHours > 104 || term.DraftSurplusHours%2 != 0 {
		return nil, nil, 0, fmt.Errorf("invalid duration or draft surplus for curriculum item %d", item)
	}
	if term.StartWeek == 0 {
		term.StartWeek = common[0]
	}
	from := slices.Index(s.Config.Weeks, term.StartWeek)
	if from < 0 {
		return nil, nil, 0, fmt.Errorf("course start week is outside the configured calendar for item %d", item)
	}
	to := min(len(s.Config.Weeks), from+term.TeachingWeeks)
	endWeek := s.Config.Weeks[to-1]
	weeks := make([]int, 0, min(len(common), term.TeachingWeeks))
	for _, week := range common {
		if week >= term.StartWeek && week <= endWeek {
			weeks = append(weeks, week)
		}
	}
	if len(weeks) == 0 {
		return nil, nil, 0, fmt.Errorf("course term has no common teaching weeks for item %d", item)
	}
	requested := required + term.DraftSurplusHours
	// An existing occurrence represents at most one pair per teaching week.
	// Keep the best diagnostic draft without inventing projection rows or dates.
	hoursPerOccurrence := blockHours * len(weeks)
	baseCapacity := hoursPerOccurrence * occurrences
	reserveUsed := 0
	if term.DraftSurplusHours != 0 && required <= baseCapacity && requested > baseCapacity {
		reserveUsed = min(reserved, (requested-baseCapacity+hoursPerOccurrence-1)/hoursPerOccurrence)
	}
	capacity := baseCapacity + reserveUsed*hoursPerOccurrence
	summary := &CourseTermSummary{CourseTerm: term, ItemID: item, Assumed: !explicit,
		AvailableWeeks: len(weeks), RequiredHours: required, PlannedHours: min(requested, capacity)}
	if !term.Confirmed {
		s.ReviewRequired = true
		if summary.Assumed {
			s.Warnings = append(s.Warnings, fmt.Sprintf("Курс %d: срок не подтверждён, для черновика принято 12 учебных недель", item))
		} else {
			s.Warnings = append(s.Warnings, fmt.Sprintf("Курс %d: заданный срок требует подтверждения", item))
		}
	}
	if to-from != term.TeachingWeeks {
		s.ReviewRequired = true
		s.Warnings = append(s.Warnings, fmt.Sprintf("Курс %d: срок выходит за пределы календаря", item))
	}
	if summary.PlannedHours < requested {
		s.ReviewRequired = true
		s.Warnings = append(s.Warnings, fmt.Sprintf("Курс %d: доступны %d из %d запрошенных академических часов", item, summary.PlannedHours, requested))
	}
	return weeks, summary, reserveUsed, nil
}
