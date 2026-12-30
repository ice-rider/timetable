package hard

import (
	"fmt"
	"math/bits"
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// Semester rules extend the base rules with calendar placement, student load, lesson order and part-time days.
const (
	SemesterPlacement Rule = 9 + iota
	StudentDailyLimit
	LessonOrder
	PartTimeDays
)

func init() {
	ruleCodes[SemesterPlacement] = "semester_placement"
	ruleCodes[StudentDailyLimit] = "student_daily_limit"
	ruleCodes[LessonOrder] = constraints.LessonOrder
	ruleCodes[PartTimeDays] = "part_time_days"
}

// SemesterPlacementIssue explains the first conflict with the lesson plan, or returns an empty string.
func SemesterPlacementIssue(s *engine.Schedule, l int32, a engine.Assignment) string {
	plan := s.Semester.Plans[l]
	if err := s.CanSet(l, a); err != nil {
		return err.Error()
	}
	if plan.Duration == 0 || a.Duration != plan.Duration || a.AlternatingWith != plan.Partner ||
		!slices.Contains(plan.Recurrence, engine.Recurrence{Weeks: a.Weeks, Parity: a.Slot.Parity}) {
		return "Длительность, учебные недели или связь подгрупп не соответствуют учебному плану"
	}
	if plan.Fixed != nil && a != *plan.Fixed {
		return "Зафиксированное занятие перемещено"
	}
	if plan.ExternalPEOnHold {
		return "ОФП оставлена на сверку с внешним расписанием; часы не засчитаны"
	}
	if s.Semester.BlocksExternalPE(l, a) {
		return "Пересечение с внешним занятием ОФП"
	}
	if !plan.Allows(a) {
		return "Слот запрещён правилами семестра"
	}
	if s.LessonRequiresRoom(l) && !slices.Contains(plan.Rooms, a.Room) {
		return "Аудитория не соответствует типу, вместимости или оборудованию"
	}
	return ""
}

// SemesterCandidateIssue checks the dynamic teacher and audience constraints of
// a compiler-validated candidate against indexed placed lessons. Room occupancy
// is checked separately by the generation attempt; the full checker remains the
// independent validator of the resulting schedule.
func SemesterCandidateIssue(s *engine.Schedule, l int32, a engine.Assignment, teachers, groups [][]int32) string {
	if err := s.CanSet(l, a); err != nil {
		return err.Error()
	}
	p := s.P
	lesson := p.Lessons[l]
	for _, t := range lesson.Teachers {
		for _, cell := range a.AvailabilityCells(p.Grid) {
			if p.TeacherAvail(t, cell) == engine.Unavailable {
				return "Недоступен преподаватель"
			}
		}
		days := uint8(1 << a.Slot.Day)
		for _, other := range teachers[t] {
			if other == l {
				continue
			}
			b := s.Assignment(other)
			if !b.Placed {
				continue
			}
			if a.Overlaps(b) && !sharedOnlinePEAssignments(s, l, a, other, b) {
				return "Занят преподаватель"
			}
			days |= 1 << b.Slot.Day
		}
		id := p.Teachers[t].ID
		if bits.OnesCount8(days) > 4 && slices.Contains(s.Semester.Config.PartTime, id) && !s.Semester.MoreDays[id] {
			return "более четырёх рабочих дней у совместителя"
		}
	}
	c := checker{s: s, p: p}
	for _, group := range c.lessonGroups(l) {
		var sameDay []int32
		for _, other := range groups[group] {
			if other == l || !c.audiencesOverlapIn(l, other, group) {
				continue
			}
			b := s.Assignment(other)
			if !b.Placed {
				continue
			}
			if a.Overlaps(b) {
				return "Занята группа или подгруппа"
			}
			if a.Slot.Day == b.Slot.Day && a.Weeks&b.Weeks != 0 {
				sameDay = append(sameDay, other)
			}
			if s.Semester.Config.RuleVersion < constraints.Current && BadOrder(s, l, a, other, b) {
				return "Нарушен порядок занятий"
			}
		}
		if len(DailyLimit(s, l, a, group, sameDay)) > 0 {
			return "Превышено ограничение дневной нагрузки студента"
		}
	}
	return ""
}

func (c *checker) semesterRules() {
	s := c.s
	reported := map[string]bool{}
	byGroup := make([][]int32, len(s.P.Groups))
	for i := range s.P.Lessons {
		if !s.Assignment(int32(i)).Placed {
			continue
		}
		for _, group := range c.lessonGroups(int32(i)) {
			byGroup[group] = append(byGroup[group], int32(i))
		}
	}
	for li := range s.P.Lessons {
		l := int32(li)
		if !c.include(l) {
			continue
		}
		a := s.Assignment(l)
		if !a.Placed {
			continue
		}
		if reason := SemesterPlacementIssue(s, l, a); reason != "" {
			c.add(Violation{Rule: SemesterPlacement, Lessons: []int32{l}, Slot: a.Slot, Message: reason})
		}
		if a.AlternatingWith != 0 {
			other, ok := s.P.LessonIndex(a.AlternatingWith)
			var b engine.Assignment
			if ok {
				b = s.Assignment(other)
			}
			if !ok || !b.Placed || a.Slot.Day != b.Slot.Day || a.Slot.Period != b.Slot.Period ||
				a.Duration != b.Duration || a.Weeks&b.Weeks != 0 || b.AlternatingWith != s.P.Lessons[l].ID {
				c.add(Violation{Rule: SemesterPlacement, Lessons: []int32{l}, Slot: a.Slot, Message: "Связанные подгруппы должны занимать общий слот в разные недели"})
			}
		}
		for _, g := range c.lessonGroups(l) {
			var sameDay []int32
			for _, o := range byGroup[g] {
				b := s.Assignment(o)
				if o == l || !b.Placed || !c.audiencesOverlapIn(l, o, g) {
					continue
				}
				if a.Slot.Day == b.Slot.Day && a.Weeks&b.Weeks != 0 {
					sameDay = append(sameDay, o)
				}
				if o < l && BadOrder(s, l, a, o, b) {
					c.addOnce(reported, Violation{Rule: LessonOrder, Lessons: []int32{o, l}, Kind: GroupResource, Resource: g, Message: "Нарушен порядок лекции, практики и лабораторной в двухнедельном цикле"})
				}
			}
			if ls := DailyLimit(s, l, a, g, sameDay); len(ls) > 0 {
				c.addOnce(reported, Violation{Rule: StudentDailyLimit, Lessons: ls, Kind: GroupResource, Resource: g, Slot: domain.Slot{Day: a.Slot.Day},
					Message: "Превышено 6 пар в день или 3 пары одной дисциплины для студента"})
			}
		}
	}
	for t, teacher := range s.P.Teachers {
		if !slices.Contains(s.Semester.Config.PartTime, teacher.ID) {
			continue
		}
		if s.Semester.MoreDays[teacher.ID] {
			continue
		}
		var days uint8
		var lessons []int32
		for l, les := range s.P.Lessons {
			a := s.Assignment(int32(l))
			if slices.Contains(les.Teachers, int32(t)) && a.Placed {
				days |= 1 << a.Slot.Day
				lessons = append(lessons, int32(l))
			}
		}
		if bits.OnesCount8(days) > 4 {
			c.add(Violation{Rule: PartTimeDays, Lessons: lessons, Kind: TeacherResource, Resource: int32(t), Message: "У совместителя более четырёх рабочих дней"})
		}
	}
}

func kindOrder(kind string) int {
	switch kind {
	case "lecture":
		return 1
	case "seminar":
		return 2
	case "lab":
		return 3
	default:
		return 0
	}
}

func at(a engine.Assignment, week int) int { return (week*7+int(a.Slot.Day))*256 + int(a.Slot.Period) }

// BadOrder compares teaching times in each two-week cycle shared by the lessons.
func BadOrder(s *engine.Schedule, l int32, a engine.Assignment, o int32, b engine.Assignment) bool {
	x, y := s.P.Lessons[l], s.P.Lessons[o]
	k, j := kindOrder(x.Kind), kindOrder(y.Kind)
	if x.Discipline != y.Discipline || k == j || k == 0 || j == 0 {
		return false
	}
	if k > j {
		a, b = b, a
	}
	for _, cycle := range s.Semester.Cycles {
		early, late := a.Weeks&cycle, b.Weeks&cycle
		if early != 0 && late != 0 && at(a, bits.TrailingZeros64(early))+a.Length() > at(b, bits.TrailingZeros64(late)) {
			return true
		}
	}
	return false
}

const (
	studentDailyPairs        = 6
	studentSubjectDailyPairs = 3
)

// DailyLimit finds a set of classes a single student could attend. A student belongs
// to one part per division. Memberships in different divisions may intersect.
func DailyLimit(s *engine.Schedule, l int32, a engine.Assignment, group int32, sameDay []int32) []int32 {
	return dailyLimitWith(s.P, s.Assignment, l, a, group, sameDay)
}

// dailyLimitWith is shared by the full checker and the read-only early gate.
// The scope and thresholds stay identical; only the assignment view differs.
func dailyLimitWith(p *engine.Problem, assignment func(int32) engine.Assignment, l int32, a engine.Assignment, group int32, sameDay []int32) []int32 {
	if len(sameDay) == 0 {
		return nil
	}
	for weeks := a.Weeks; weeks != 0; weeks &= weeks - 1 {
		week := weeks & -weeks
		var entries []int32
		pairs, subject := a.Length(), a.Length()
		discipline := p.Lessons[l].Discipline
		for _, o := range sameDay {
			b := assignment(o)
			if b.Weeks&week == 0 {
				continue
			}
			entries = append(entries, o)
			pairs += b.Length()
			if p.Lessons[o].Discipline == discipline {
				subject += b.Length()
			}
		}
		if pairs <= studentDailyPairs && subject <= studentSubjectDailyPairs {
			continue
		}
		selected := []int32{l}
		membership := make([]uint8, p.Divisions)
		var find func(int, int, int) bool
		find = func(idx, total, subject int) bool {
			if total > studentDailyPairs || subject > studentSubjectDailyPairs {
				return true
			}
			for j := idx; j < len(entries); j++ {
				o := entries[j]
				length := assignment(o).Length()
				next := subject
				if p.Lessons[o].Discipline == discipline {
					next += length
				}
				for _, u := range p.Lessons[o].Units {
					unit := p.Units[u]
					if unit.Group != group {
						continue
					}
					old := uint8(0)
					if unit.Division != engine.None {
						old = membership[unit.Division]
						if old != 0 && old != unit.Part {
							continue
						}
						membership[unit.Division] = unit.Part
					}
					selected = append(selected, o)
					if find(j+1, total+length, next) {
						return true
					}
					selected = selected[:len(selected)-1]
					if unit.Division != engine.None {
						membership[unit.Division] = old
					}
				}
			}
			return false
		}
		for _, u := range p.Lessons[l].Units {
			unit := p.Units[u]
			if unit.Group != group {
				continue
			}
			if unit.Division != engine.None {
				membership[unit.Division] = unit.Part
			}
			if find(0, a.Length(), a.Length()) {
				return selected
			}
			if unit.Division != engine.None {
				membership[unit.Division] = 0
			}
		}
	}
	return nil
}

// OutstandingLessonIDs identifies active occurrences still requiring a slot or
// a physical room. Legacy projections and externally organized VUC rows are
// intentionally absent from an exact-week schedule and must not block it.
func OutstandingLessonIDs(s *engine.Schedule) []int64 {
	var ids []int64
	for i, lesson := range s.P.Lessons {
		if s.Semester != nil && s.Semester.Plans[i].Duration == 0 || s.Semester == nil && lesson.DraftReserve {
			continue
		}
		if needsPlacement(s, int32(i)) {
			ids = append(ids, int64(lesson.ID))
		}
	}
	return ids
}

func needsPlacement(s *engine.Schedule, lesson int32) bool {
	a := s.Assignment(lesson)
	return !a.Placed || s.LessonRequiresRoom(lesson) && a.Room == engine.None
}

// SemesterWorkloadCoverage reports the curriculum shortfall and actual surplus
// separately. Surplus in one item must never offset missing load in another.
func SemesterWorkloadCoverage(s *engine.Schedule) (missing, surplus, active int) {
	if s.Semester == nil {
		return 0, 0, 0
	}
	var courseHours map[int64]int
	if len(s.Semester.CourseTerms) != 0 {
		courseHours = make(map[int64]int, len(s.Semester.CourseTerms))
		for _, course := range s.Semester.CourseTerms {
			courseHours[course.ItemID] = 0
		}
	}
	for i, plan := range s.Semester.Plans {
		if plan.Duration == 0 {
			continue
		}
		active++
		l := int32(i)
		outstanding := needsPlacement(s, l)
		if _, isCourse := courseHours[plan.SeriesID]; isCourse {
			if !outstanding {
				a := s.Assignment(l)
				courseHours[plan.SeriesID] += 2 * a.Length() * bits.OnesCount64(a.Weeks)
			}
		} else if outstanding {
			missing += plan.Hours
		}
	}
	for _, course := range s.Semester.CourseTerms {
		delta := courseHours[course.ItemID] - course.RequiredHours
		if delta < 0 {
			missing += -delta
		} else {
			surplus += delta
		}
	}
	return
}

// MissingSemesterHours returns the uncovered academic hours and number of active lesson plans.
func MissingSemesterHours(s *engine.Schedule) (hours int, active int) {
	hours, _, active = SemesterWorkloadCoverage(s)
	return
}

// MissingReason describes why the lesson remains unplaced and how many hours it represents.
func MissingReason(s *engine.Schedule, l int32) string {
	plan := s.Semester.Plans[l]
	if reason := s.MissingReasons[s.P.Lessons[l].ID]; reason != "" {
		return fmt.Sprintf("%s (%d ак. ч.)", reason, plan.Hours)
	}
	if s.LessonRequiresRoom(l) && len(plan.Rooms) == 0 {
		return fmt.Sprintf("Нет аудитории нужного типа, вместимости и оборудования (%d ак. ч.)", plan.Hours)
	}
	return fmt.Sprintf("Не найден разрешённый слот без накладок и нарушений дневных лимитов или порядка занятий (%d ак. ч.)", plan.Hours)
}
