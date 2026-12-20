package soft

import (
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func exactGroupStudyPeriod(group engine.Group, _ domain.Day, period, gridLength int) int {
	if group.StudyForm != "full_time" || group.Course < 1 || period < 1 || period > gridLength {
		return 0
	}
	if group.EducationLevel == "master" {
		// Apply on every teaching day. Otherwise an early Saturday would
		// artificially look equivalent to the preferred weekday periods.
		firstTarget := min(6, gridLength)
		if period < firstTarget {
			return 8 * (firstTarget - period)
		}
		return 3 * max(0, period-7)
	}
	if group.EducationLevel != "bachelor" && group.EducationLevel != "specialist" {
		return 0
	}
	switch {
	case group.Course >= 1 && group.Course <= 3:
		return period - 1 + 3*max(0, period-4)
	case group.Course == 4:
		return gridLength - period
	default:
		return 0
	}
}

// A stream is scored once, weighted by its distinct audience composition.
// Multiple divisions of one group may overlap: use the largest represented
// division (or the entire group), not their sum.
func (e *Evaluator) exactStudyPeriodPenalty(lesson int32, day domain.Day, period int) int {
	return e.studyPeriodForAudience(lesson, day, period, false)
}

// ConstructionStudyPeriodPenalties are a local ordering hint, not the final score.
// The index is the actual 1-based period. Junior cohorts get an explicit
// additional cost for moving out of periods 1–3 only during construction.
func (e *Evaluator) ConstructionStudyPeriodPenalties(lesson int32) []int {
	penalties := make([]int, int(e.p.Grid.PeriodsPerDay)+1)
	for period := 1; period < len(penalties); period++ {
		// The exact course preference depends on the period, not the weekday.
		penalties[period] = e.studyPeriodForAudience(lesson, domain.Monday, period, true)
	}
	return penalties
}

func (e *Evaluator) studyPeriodForAudience(lesson int32, day domain.Day, period int, construction bool) int {
	weighted, total := 0, 0
	for _, groupIndex := range e.groupsOf[lesson] {
		group := e.p.Groups[groupIndex]
		groupSize := max(1, group.Size)
		units := e.p.Lessons[lesson].Units
		students := 0
		for _, u := range units {
			unit := e.p.Units[u]
			if unit.Group != groupIndex {
				continue
			}
			if unit.Division == engine.None {
				students = groupSize
				break
			}
			divSize := 0
			for _, v := range units {
				other := e.p.Units[v]
				if other.Group == groupIndex && other.Division == unit.Division {
					divSize += other.Size
				}
			}
			students = max(students, divSize)
		}
		students = min(groupSize, max(1, students))
		total += students
		cost := exactGroupStudyPeriod(group, day, period, int(e.p.Grid.PeriodsPerDay))
		if construction && group.StudyForm == "full_time" &&
			(group.EducationLevel == "bachelor" || group.EducationLevel == "specialist") {
			switch {
			case group.Course >= 1 && group.Course <= 3 && period > 3:
				cost += 4
			case group.Course == 4:
				// Prefer the later half, not a queue at the final bell.
				// The completed-schedule score still gently favors later periods.
				cost = max(0, min(4, int(e.p.Grid.PeriodsPerDay))-period)
			}
		}
		weighted += students * cost
	}
	if total == 0 {
		return 0
	}
	return (weighted + total/2) / total
}
