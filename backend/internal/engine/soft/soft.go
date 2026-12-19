// Package soft computes soft-constraint penalties (research §3) with a per-criterion breakdown.
//
// The penalty is a sum over small independent scopes — one group's day, one teacher's day or
// week, one curriculum item, one lesson, one room. A move only changes the scopes its lessons
// touch before and after the move, so its delta is measured on those scopes alone instead of
// recomputing the whole schedule.
package soft

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
)

// Criterion identifies a soft criterion.
type Criterion uint8

// Soft criteria. The raw value of each is a count; see the comments for the unit.
const (
	Gaps                  Criterion = iota // empty periods between lessons of a group or teacher in a day
	BuildingTransitions                    // building changes between consecutive lessons in a day
	TeacherCompactness                     // teaching days per teacher and week (fewer = more free days)
	MinWorkingDays                         // missing distinct days for lessons of one curriculum item
	CurriculumCompactness                  // isolated lessons of a group in a day with other lessons
	RoomStability                          // extra rooms used by lessons of one curriculum item
	CapacityWaste                          // empty seats in assigned rooms, in tens of seats
	EdgeSlots                              // lessons in the first or last period of the day
	RoomCount                              // rooms used at least once
	Preferences                            // lessons in undesired slots of a teacher or room
	StudyPeriod                            // teaching-period preference by study form, level and course
	HistoricalPreferences                  // confirmed historical weekday, period, and room preferences
	SubgroupGaps                           // empty periods between lessons of an individual subgroup, including whole-group lessons
	NumCriteria
)

var criterionKeys = [NumCriteria]string{
	"gaps", "corpus_transitions", "teacher_compactness", "min_working_days", "curriculum_compactness",
	"room_stability", "room_capacity_waste", "edge_slots", "room_count", "teacher_preferences", "study_period", "historical_preferences", "subgroup_gaps",
}

// Key returns the stable identifier used in JSON configuration (arch §14.2).
func (c Criterion) Key() string {
	if c < NumCriteria {
		return criterionKeys[c]
	}
	return fmt.Sprintf("criterion_%d", c)
}

// ParseCriterion is the inverse of Key.
func ParseCriterion(key string) (Criterion, bool) {
	i := slices.Index(criterionKeys[:], key)
	return Criterion(i), i >= 0
}

// Weights holds one multiplier per criterion.
type Weights [NumCriteria]float64

// DefaultWeights prioritizes ordinary windows (10), subgroup windows (7),
// and building transitions (5), followed by the remaining preferences.
func DefaultWeights() Weights {
	var w Weights
	w[Gaps] = 10
	w[SubgroupGaps] = 7
	w[BuildingTransitions] = 5
	w[TeacherCompactness] = 1
	w[MinWorkingDays] = 2
	w[CurriculumCompactness] = 2
	w[RoomStability] = 1
	w[CapacityWaste] = 1
	w[EdgeSlots] = 2
	w[RoomCount] = 0
	w[Preferences] = 5
	w[StudyPeriod] = 1
	w[HistoricalPreferences] = 0.05
	return w
}

// Breakdown holds raw criterion values.
type Breakdown [NumCriteria]int

// Add returns b + o.
func (b Breakdown) Add(o Breakdown) Breakdown {
	for i := range b {
		b[i] += o[i]
	}
	return b
}

// Sub returns b - o.
func (b Breakdown) Sub(o Breakdown) Breakdown {
	for i := range b {
		b[i] -= o[i]
	}
	return b
}

// Total returns the weighted sum.
func (b Breakdown) Total(w Weights) float64 {
	var t float64
	for i, v := range b {
		t += w[i] * float64(v)
	}
	return t
}

// Weighted returns the weighted value of every criterion.
func (b Breakdown) Weighted(w Weights) [NumCriteria]float64 {
	var out [NumCriteria]float64
	for i, v := range b {
		out[i] = w[i] * float64(v)
	}
	return out
}

// Evaluator measures soft penalties of schedules of one problem. It is immutable and safe for
// concurrent use; the schedule passed to its methods is only read.
type Evaluator struct {
	p                 *engine.Problem
	history           preferences.Set
	byUnit            [][]int32
	subgroupSchedules [][]int32
	byGroup           [][]int32
	unitsByGroup      [][]int32
	byTeacher         [][]int32
	byItem            map[int64][]int32
	items             []int64
	groupsOf          [][]int32 // distinct groups per lesson
}

// New precomputes the lesson indexes the evaluator needs.
func New(p *engine.Problem) *Evaluator {
	return NewWithHistory(p, nil)
}

// NewWithHistory adds optional confirmed historical preferences to an evaluator.
// The set is read-only for the lifetime of the evaluator.
func NewWithHistory(p *engine.Problem, history preferences.Set) *Evaluator {
	e := &Evaluator{
		p:                 p,
		history:           history.Clone(),
		byUnit:            make([][]int32, len(p.Units)),
		subgroupSchedules: make([][]int32, len(p.Units)),
		byGroup:           make([][]int32, len(p.Groups)),
		unitsByGroup:      make([][]int32, len(p.Groups)),
		byTeacher:         make([][]int32, len(p.Teachers)),
		byItem:            map[int64][]int32{},
		groupsOf:          make([][]int32, len(p.Lessons)),
	}
	for index, unit := range p.Units {
		e.unitsByGroup[unit.Group] = append(e.unitsByGroup[unit.Group], int32(index))
	}
	for li, l := range p.Lessons {
		idx := int32(li)
		for _, member := range l.Teachers {
			e.byTeacher[member] = append(e.byTeacher[member], idx)
		}

		if _, ok := e.byItem[l.Item]; !ok {
			e.items = append(e.items, l.Item)
		}
		e.byItem[l.Item] = append(e.byItem[l.Item], idx)
		for _, u := range l.Units {
			e.byUnit[u] = append(e.byUnit[u], idx)
			g := p.Units[u].Group
			if !slices.Contains(e.groupsOf[li], g) {
				e.groupsOf[li] = append(e.groupsOf[li], g)
				e.byGroup[g] = append(e.byGroup[g], idx)
			}
		}
	}
	for _, units := range e.unitsByGroup {
		var whole []int32
		for _, u := range units {
			if p.Units[u].Division == engine.None {
				whole = append(whole, e.byUnit[u]...)
			}
		}
		for _, u := range units {
			if p.Units[u].Division != engine.None {
				e.subgroupSchedules[u] = slices.Concat(whole, e.byUnit[u])
			}
		}
	}
	return e
}

// ScopeKind distinguishes scope types.
type ScopeKind uint8

// Scope kinds.
const (
	GroupDay ScopeKind = iota
	TeacherDay
	TeacherWeek
	Item
	Lesson
	Room
	GroupRooms
)

// Scope is one independent part of the penalty.
type Scope struct {
	Kind ScopeKind
	ID   int64 // group, teacher, lesson or room index, or curriculum item ID
	Day  domain.Day
	Week uint8 // 0 odd, 1 even
}

// ScopeSet collects distinct scopes.
type ScopeSet struct {
	list []Scope
	seen map[Scope]struct{}
}

func (ss *ScopeSet) add(s Scope) {
	if ss.seen == nil {
		ss.seen = map[Scope]struct{}{}
	}
	if _, ok := ss.seen[s]; ok {
		return
	}
	ss.seen[s] = struct{}{}
	ss.list = append(ss.list, s)
}

// Len returns the number of scopes.
func (ss *ScopeSet) Len() int { return len(ss.list) }

// Reset empties the set and keeps its memory, for evaluating many moves in a loop.
func (ss *ScopeSet) Reset() {
	ss.list = ss.list[:0]
	clear(ss.seen)
}

// AddLesson adds the scopes lesson l affects when it has assignment a. Call it with both the
// old and the new assignment of every lesson a move changes.
func (e *Evaluator) AddLesson(ss *ScopeSet, l int32, a engine.Assignment) {
	les := &e.p.Lessons[l]
	ss.add(Scope{Kind: Item, ID: les.Item})
	ss.add(Scope{Kind: Lesson, ID: int64(l)})
	if !a.Placed {
		return
	}
	for _, w := range assignmentWeeks(a) {
		for _, g := range e.groupsOf[l] {
			ss.add(Scope{Kind: GroupRooms, ID: int64(g)})
		}
		for _, g := range e.groupsOf[l] {
			ss.add(Scope{Kind: GroupDay, ID: int64(g), Day: a.Slot.Day, Week: w})
		}
		for _, member := range les.Teachers {
			ss.add(Scope{Kind: TeacherDay, ID: int64(member), Day: a.Slot.Day, Week: w})
			ss.add(Scope{Kind: TeacherWeek, ID: int64(member), Week: w})
		}
	}
	if a.Room != engine.None {
		ss.add(Scope{Kind: Room, ID: int64(a.Room)})
	}
}

// Measure returns the penalty of the given scopes in schedule s.
func (e *Evaluator) Measure(s *engine.Schedule, ss *ScopeSet) Breakdown {
	var b Breakdown
	for _, sc := range ss.list {
		e.measure(s, sc, &b)
	}
	// Manual edits can free or occupy a historical alternative of an untouched lesson.
	// Measure that criterion on the whole saved snapshot, independently of change scopes.
	if len(s.HistoricalPreferences) > 0 && e.history == nil {
		b[HistoricalPreferences] = 0
		for key := range s.HistoricalPreferences {
			if id, err := strconv.ParseInt(key, 10, 64); err == nil {
				if l, ok := e.p.LessonIndex(domain.LessonID(id)); ok {
					b[HistoricalPreferences] += e.historicalLesson(s, l)
				}
			}
		}
	}
	return b
}

// Full returns the penalty of the whole schedule.
func (e *Evaluator) Full(s *engine.Schedule) Breakdown {
	var b Breakdown
	for _, w := range scheduleWeeks(s) {

		for d := range e.p.Grid.Days {
			for g := range e.p.Groups {
				e.measure(s, Scope{Kind: GroupDay, ID: int64(g), Day: domain.Day(d), Week: w}, &b)
			}
			for t := range e.p.Teachers {
				e.measure(s, Scope{Kind: TeacherDay, ID: int64(t), Day: domain.Day(d), Week: w}, &b)
			}
		}
		for t := range e.p.Teachers {
			e.measure(s, Scope{Kind: TeacherWeek, ID: int64(t), Week: w}, &b)
		}
	}
	for _, it := range e.items {
		e.measure(s, Scope{Kind: Item, ID: it}, &b)
	}
	for g := range e.p.Groups {
		e.measure(s, Scope{Kind: GroupRooms, ID: int64(g)}, &b)
	}
	for l := range e.p.Lessons {
		e.measure(s, Scope{Kind: Lesson, ID: int64(l)}, &b)
	}
	for r := range e.p.Rooms {
		e.measure(s, Scope{Kind: Room, ID: int64(r)}, &b)
	}
	return b
}

// GapLessons returns movable placed lessons on resource days that have an
// internal gap, using the same teacher and student-unit scopes as the score.
func (e *Evaluator) GapLessons(s *engine.Schedule, includeSubgroups bool) []int32 {
	marked := make([]bool, len(e.p.Lessons))
	mark := func(lessons []int32) {
		for _, week := range scheduleWeeks(s) {
			var masks [7]uint32
			for _, lesson := range lessons {
				a := s.Assignment(lesson)
				if !a.Placed || !assignmentCovers(a, week) {
					continue
				}
				for offset := range a.Length() {
					masks[a.Slot.Day] |= 1 << (int(a.Slot.Period) + offset)
				}
			}
			var gapDays uint8
			for day, mask := range masks {
				if gapCount(mask) > 0 {
					gapDays |= 1 << day
				}
			}
			if gapDays == 0 {
				continue
			}
			for _, lesson := range lessons {
				a := s.Assignment(lesson)
				if a.Placed && !a.Pinned && gapDays&(1<<a.Slot.Day) != 0 && assignmentCovers(a, week) {
					marked[lesson] = true
				}
			}
		}
	}
	for _, lessons := range e.byGroup {
		mark(lessons)
	}
	if includeSubgroups {
		for _, lessons := range e.subgroupSchedules {
			if len(lessons) > 0 {
				mark(lessons)
			}
		}
	}
	for _, lessons := range e.byTeacher {
		mark(lessons)
	}
	var result []int32
	for i, present := range marked {
		if present {
			result = append(result, int32(i))
		}
	}
	return result
}

func (e *Evaluator) dayMask(s *engine.Schedule, lessons []int32, day domain.Day, week uint8) uint32 {
	var mask uint32
	for _, lesson := range lessons {
		a := s.Assignment(lesson)
		if a.Placed && a.Slot.Day == day && assignmentCovers(a, week) {
			for offset := range a.Length() {
				mask |= 1 << (int(a.Slot.Period) + offset)
			}
		}
	}
	return mask
}

func gapCount(mask uint32) int {
	if mask == 0 {
		return 0
	}
	return bits.Len32(mask) - bits.TrailingZeros32(mask) - bits.OnesCount32(mask)
}

// OrderedCriteria keeps window metrics adjacent in reports without changing
// the stable numeric order used by saved optimizer checkpoints.
func OrderedCriteria() []Criterion {
	order := []Criterion{Gaps, SubgroupGaps}
	for c := Criterion(0); c < NumCriteria; c++ {
		if c != Gaps && c != SubgroupGaps {
			order = append(order, c)
		}
	}
	return order
}

// ForGroup returns the penalties of group g's days in both weeks: gaps, building transitions
// and isolated lessons.
func (e *Evaluator) ForGroup(s *engine.Schedule, g int32) Breakdown {
	var b Breakdown
	for _, w := range scheduleWeeks(s) {
		for d := range e.p.Grid.Days {
			e.measure(s, Scope{Kind: GroupDay, ID: int64(g), Day: domain.Day(d), Week: w}, &b)
		}
	}
	return b
}

// ForTeacher returns the penalties of teacher t's days and weeks: gaps, building transitions
// and teaching days.
func (e *Evaluator) ForTeacher(s *engine.Schedule, t int32) Breakdown {
	var b Breakdown
	for _, w := range scheduleWeeks(s) {
		for d := range e.p.Grid.Days {
			e.measure(s, Scope{Kind: TeacherDay, ID: int64(t), Day: domain.Day(d), Week: w}, &b)
		}
		e.measure(s, Scope{Kind: TeacherWeek, ID: int64(t), Week: w}, &b)
	}
	return b
}

func (e *Evaluator) measure(s *engine.Schedule, sc Scope, b *Breakdown) {
	switch sc.Kind {
	case GroupDay:
		group := int32(sc.ID)
		var groupScore Breakdown
		for _, u := range e.unitsByGroup[group] {
			e.measureDay(s, e.byUnit[u], sc.Day, sc.Week, true, &groupScore)
			if e.p.Units[u].Division != engine.None {
				groupScore[SubgroupGaps] += gapCount(e.dayMask(s, e.subgroupSchedules[u], sc.Day, sc.Week))
			}
		}
		// The established transition/compactness scopes remain per unit. Count
		// ordinary windows once on the combined group schedule.
		groupScore[Gaps] = gapCount(e.dayMask(s, e.byGroup[group], sc.Day, sc.Week))
		*b = b.Add(groupScore)
	case TeacherDay:
		e.measureDay(s, e.byTeacher[sc.ID], sc.Day, sc.Week, false, b)
	case TeacherWeek:
		b[TeacherCompactness] += e.teachingDays(s, e.byTeacher[sc.ID], sc.Week)
	case Item:
		e.measureItem(s, e.byItem[sc.ID], b)
	case GroupRooms:
		e.measureGroupRooms(s, int32(sc.ID), b)
	case Lesson:
		e.measureLesson(s, int32(sc.ID), b)
	case Room:
		if e.roomUsed(s, int32(sc.ID)) {
			b[RoomCount]++
		}
	}
}

// measureGroupRooms keeps room use stable across real lesson positions for a group and
// discipline. Same-kind positions are a strong relationship; different kinds receive a
// weaker relationship only when a room can serve both kinds and equipment requirements.
func (e *Evaluator) measureGroupRooms(s *engine.Schedule, group int32, b *Breakdown) {
	type bucket struct {
		kind  string
		rooms []int32
	}
	buckets := map[int32]*bucket{}
	var bucketIDs []int32
	for _, li := range e.byGroup[group] {
		lesson := e.p.Lessons[li]
		a := s.Assignment(li)
		if !a.Placed || a.Room == engine.None {
			continue
		}
		// Candidate room overlap captures compatible room type and required equipment.
		var bucketID int32 = -1
		for _, id := range bucketIDs {
			existing := buckets[id]
			if e.p.Lessons[id].Discipline == lesson.Discipline && existing.kind == lesson.Kind &&
				candidateRoomsOverlap(e.p.Lessons[id].Rooms, lesson.Rooms) {
				bucketID = id
				break
			}
		}
		if bucketID < 0 {
			bucketID = li
			bucketIDs = append(bucketIDs, bucketID)
			buckets[bucketID] = &bucket{kind: lesson.Kind}
		}
		if !slices.Contains(buckets[bucketID].rooms, a.Room) {
			buckets[bucketID].rooms = append(buckets[bucketID].rooms, a.Room)
		}
	}
	for _, groupBucket := range buckets {
		if len(groupBucket.rooms) > 1 {
			b[RoomStability] += len(groupBucket.rooms) - 1
		}
	}
	// A cross-kind room mismatch is counted once as a weak tie, and only where the
	// lessons have at least one common candidate room (same type/equipment-compatible).
	for id, left := range buckets {
		for otherID, right := range buckets {
			if otherID <= id || left.kind == right.kind ||
				e.p.Lessons[id].Discipline != e.p.Lessons[otherID].Discipline ||
				!candidateRoomsOverlap(e.p.Lessons[id].Rooms, e.p.Lessons[otherID].Rooms) {
				continue
			}
			if !slices.Equal(left.rooms, right.rooms) {
				b[RoomStability]++
			}
		}
	}
}

func candidateRoomsOverlap(a, b []int32) bool {
	for _, room := range a {
		if slices.Contains(b, room) {
			return true
		}
	}
	return false
}

// maxPeriods bounds PeriodsPerDay (see migrations: 1..16).
const maxPeriods = 16

// measureDay adds gaps, building transitions and (for groups) isolated lessons of one day.
func (e *Evaluator) measureDay(s *engine.Schedule, lessons []int32, day domain.Day, week uint8, group bool, b *Breakdown) {
	var busy [maxPeriods + 2]bool
	var building [maxPeriods + 2]int32
	for i := range building {
		building[i] = engine.None
	}
	count := 0
	for _, l := range lessons {
		a := s.Assignment(l)
		if !a.Placed || a.Slot.Day != day || !assignmentCovers(a, week) {
			continue
		}
		for offset := range a.Length() {
			p := int(a.Slot.Period) + offset
			if !busy[p] {
				busy[p] = true
				count++
			}
			if a.Room != engine.None {
				bi := e.p.Rooms[a.Room].Building
				if building[p] == engine.None || bi < building[p] {
					building[p] = bi
				}
			}
		}
	}
	if count == 0 {
		return
	}
	first, last := -1, -1
	prevBuilding := engine.None
	for p := 1; p <= int(e.p.Grid.PeriodsPerDay); p++ {
		if !busy[p] {
			continue
		}
		if first < 0 {
			first = p
		}
		last = p
		if building[p] != engine.None {
			if prevBuilding != engine.None && building[p] != prevBuilding {
				b[BuildingTransitions]++
			}
			prevBuilding = building[p]
		}
		if group && count > 1 && !busy[p-1] && !busy[p+1] {
			b[CurriculumCompactness]++
		}
	}
	b[Gaps] += last - first + 1 - count
}

func (e *Evaluator) teachingDays(s *engine.Schedule, lessons []int32, week uint8) int {
	var days uint8 // bitmask
	for _, l := range lessons {
		a := s.Assignment(l)
		if a.Placed && assignmentCovers(a, week) {
			days |= 1 << a.Slot.Day
		}
	}
	n := 0
	for ; days != 0; days &= days - 1 {
		n++
	}
	return n
}

func (e *Evaluator) measureItem(s *engine.Schedule, lessons []int32, b *Breakdown) {
	var days uint8
	var rooms []int32
	placed := 0
	for _, l := range lessons {
		a := s.Assignment(l)
		if !a.Placed {
			continue
		}
		placed++
		days |= 1 << a.Slot.Day
		if a.Room != engine.None && !slices.Contains(rooms, a.Room) {
			rooms = append(rooms, a.Room)
		}
	}
	distinct := 0
	for ; days != 0; days &= days - 1 {
		distinct++
	}
	b[MinWorkingDays] += min(placed, int(e.p.Grid.Days)) - distinct
}

func (e *Evaluator) measureLesson(s *engine.Schedule, l int32, b *Breakdown) {
	a := s.Assignment(l)
	if !a.Placed {
		return
	}
	les := &e.p.Lessons[l]
	if !e.hasStudyPeriodProfile(l) && (a.Slot.Period == 1 || int(a.Slot.Period)+a.Length()-1 == int(e.p.Grid.PeriodsPerDay)) {
		b[EdgeSlots]++
	}
	for offset := range a.Length() {
		period := int(a.Slot.Period) + offset
		if s.Semester != nil && s.Semester.Config.ExactStudyPeriod && a.Weeks != 0 {
			b[StudyPeriod] += bits.OnesCount64(a.Weeks) * e.exactStudyPeriodPenalty(l, a.Slot.Day, period)
		} else {
			b[StudyPeriod] += e.studyPeriodPenalty(l, a.Slot.Day, period)
		}
	}
	b[HistoricalPreferences] += e.historicalLesson(s, l)
	semesterEvent := s.Semester != nil && int(l) < len(s.Semester.Plans) && s.Semester.Plans[l].EventKind == "pe_online"
	undesired := !semesterEvent && len(les.PreferredSlots) > 0 && !slices.ContainsFunc(les.PreferredSlots, func(slot domain.PreferredSlot) bool {
		return slot.Day == a.Slot.Day.String() && slot.Period == a.Slot.Period
	})
	vucDayPenalty := 0
	hasGroupVUCDays := slices.ContainsFunc(e.p.Groups, func(group engine.Group) bool { return group.VUCDay != "" })
	if s.Semester != nil && !hasGroupVUCDays && s.Semester.Config.VUCDay != "" &&
		a.Slot.Day.String() == s.Semester.Config.VUCDay &&
		!isVUCLesson(e.p, les) {
		// Keep the selected VUC day clear for other classes; the weight makes this a
		// strong preference while ordinary hard resource conflicts still prevent overlap.
		vucDayPenalty = 20
	}
	cells := a.AvailabilityCells(e.p.Grid)
	if !semesterEvent && s.Semester != nil && s.Semester.Config.RuleVersion >= constraints.Current {
		for _, member := range les.Teachers {
			if slices.Contains(e.p.Teachers[member].Avail, engine.Preferred) &&
				!slices.ContainsFunc(cells, func(cell int) bool { return e.p.TeacherAvail(member, cell) == engine.Preferred }) {
				undesired = true
			}
		}
		if a.Room != engine.None && slices.Contains(e.p.Rooms[a.Room].Avail, engine.Preferred) &&
			!slices.ContainsFunc(cells, func(cell int) bool { return e.p.RoomAvail(a.Room, cell) == engine.Preferred }) {
			undesired = true
		}
	}
	for _, c := range cells {
		for _, member := range les.Teachers {
			if e.p.TeacherAvail(member, c) == engine.Undesired {
				undesired = true
			}

		}
		if a.Room != engine.None && e.p.RoomAvail(a.Room, c) == engine.Undesired {
			undesired = true
		}
	}
	if undesired {
		b[Preferences]++
	}
	b[Preferences] += vucDayPenalty
	if a.Room != engine.None {
		if waste := e.p.Rooms[a.Room].Capacity - les.Size; waste > 0 {
			b[CapacityWaste] += waste / 10
		}
	}
}

func (e *Evaluator) historicalLesson(s *engine.Schedule, l int32) int {
	history := e.history
	if history == nil {
		history = s.HistoricalPreferences
	}
	if len(history) == 0 {
		return 0
	}
	a := s.Assignment(l)
	if !a.Placed {
		return 0
	}
	frequency, ok := history[strconv.FormatInt(int64(e.p.Lessons[l].ID), 10)]
	if !ok {
		return 0
	}
	eligible := len(frequency.Rooms) > 0 && hasEligibleHistoricalRoom(s, l, frequency.Rooms, a.AvailabilityCells(e.p.Grid))
	return preferences.Penalty(frequency, a.Slot.Day, a.Slot.Period, roomName(e.p, a.Room), eligible)
}

func roomName(p *engine.Problem, room int32) string {
	if room < 0 || int(room) >= len(p.Rooms) {
		return ""
	}
	return p.Rooms[room].Name
}

func hasEligibleHistoricalRoom(s *engine.Schedule, lessonIndex int32, historical map[string]int, cells []int) bool {
	p, lesson := s.P, &s.P.Lessons[lessonIndex]
	assignment := s.Assignment(lessonIndex)
	for _, roomIndex := range lesson.Rooms {
		if roomIndex < 0 || int(roomIndex) >= len(p.Rooms) {
			continue
		}
		room := p.Rooms[roomIndex]
		if historical[normalizeRoom(room.Name)] == 0 || room.Capacity < lesson.Size || !containsEquipment(room.Equipment, lesson.RequiredEquipment) {
			continue
		}
		if slices.ContainsFunc(cells, func(cell int) bool { return p.RoomAvail(roomIndex, cell) == engine.Unavailable }) {
			continue
		}
		ownLoad := 0
		if assignment.Placed && assignment.Room == roomIndex {
			ownLoad = 1
		}
		if slices.ContainsFunc(cells, func(cell int) bool { return s.RoomLoad(roomIndex, cell) > ownLoad }) {
			if s.Semester == nil {
				continue
			}
			blocked := false
			for i := range p.Lessons {
				other := s.Assignment(int32(i))
				if int32(i) != lessonIndex && other.Placed && other.Room == roomIndex && assignment.Overlaps(other) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
		}
		return true
	}
	return false
}

func containsEquipment(available, required []string) bool {
	for _, item := range required {
		if !slices.Contains(available, item) {
			return false
		}
	}
	return true
}

func normalizeRoom(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

var studyPeriodProfiles = map[string][]int{
	"bachelor_1_3":   {0, 0, 0, 1, 4, 9, 14},
	"bachelor_4":     {3, 2, 1, 1, 0, 0, 0},
	"master_weekday": {30, 30, 25, 20, 8, 0, 0},
}

func groupStudyPeriodPenalty(group engine.Group, day domain.Day, period int) (int, bool) {
	if period < 1 || period > 7 {
		return 0, false
	}
	if group.StudyForm == "part_time" || group.StudyForm == "correspondence" {
		return 0, true
	}
	if group.StudyForm != "full_time" {
		return 0, false
	}
	if group.EducationLevel == "master" {
		if day >= domain.Saturday {
			return 0, true
		}
		return studyPeriodProfiles["master_weekday"][period-1], true
	}
	if group.EducationLevel != "bachelor" && group.EducationLevel != "specialist" {
		return 0, false
	}
	switch {
	case group.Course >= 1 && group.Course <= 3:
		return studyPeriodProfiles["bachelor_1_3"][period-1], true
	case group.Course == 4:
		return studyPeriodProfiles["bachelor_4"][period-1], true
	case group.Course > 4:
		return 0, true
	default:
		return 0, false
	}
}

func (e *Evaluator) hasStudyPeriodProfile(lesson int32) bool {
	for _, group := range e.groupsOf[lesson] {
		if _, ok := groupStudyPeriodPenalty(e.p.Groups[group], domain.Monday, 1); ok {
			return true
		}
	}
	return false
}

// studyPeriodPenalty uses student counts to combine mixed streams. The resulting
// per-pair value stays on the same scale as the published profile matrix.
func (e *Evaluator) studyPeriodPenalty(lesson int32, day domain.Day, period int) int {
	var weighted, total int
	for _, groupIndex := range e.groupsOf[lesson] {
		group := e.p.Groups[groupIndex]
		students := 0
		for _, unitIndex := range e.p.Lessons[lesson].Units {
			unit := e.p.Units[unitIndex]
			if unit.Group == groupIndex {
				students += unit.Size
			}
		}
		if students <= 0 {
			students = 1
		}
		value, _ := groupStudyPeriodPenalty(group, day, period)
		weighted += value * students
		total += students
	}
	if total == 0 {
		return 0
	}
	return (weighted + total/2) / total
}

func isVUCLesson(p *engine.Problem, lesson *engine.Lesson) bool {
	return strings.EqualFold(strings.TrimSpace(p.Disciplines[lesson.Discipline].Name), "Основы военной подготовки")
}

func (e *Evaluator) roomUsed(s *engine.Schedule, r int32) bool {
	for c := range e.p.Grid.CellCount() {
		if s.RoomLoad(r, c) > 0 {
			return true
		}
	}
	return false
}

func weeksOf(p domain.Parity) []uint8 {
	switch p {
	case domain.OddWeek:
		return []uint8{0}
	case domain.EvenWeek:
		return []uint8{1}
	default:
		return []uint8{0, 1}
	}
}

func coversWeek(p domain.Parity, week uint8) bool {
	return p == domain.EveryWeek || (p == domain.OddWeek) == (week == 0)
}

func assignmentWeeks(a engine.Assignment) []uint8 {
	if a.Weeks == 0 {
		return weeksOf(a.Slot.Parity)
	}
	var weeks []uint8
	for _, w := range a.TeachingWeeks() {
		weeks = append(weeks, uint8(w-1))
	}
	return weeks
}

func scheduleWeeks(s *engine.Schedule) []uint8 {
	calendar := s.TeachingWeeks
	if s.Semester != nil {
		calendar = s.Semester.Config.Weeks
	}
	if len(calendar) == 0 {
		return []uint8{0, 1}
	}
	weeks := make([]uint8, 0, len(calendar))
	for _, w := range calendar {
		weeks = append(weeks, uint8(w-1))
	}
	return weeks
}

func assignmentCovers(a engine.Assignment, week uint8) bool {
	if a.Weeks != 0 {
		return a.Weeks&(1<<week) != 0
	}
	return coversWeek(a.Slot.Parity, week)
}
