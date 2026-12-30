package hard

import (
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// StudentDayChange is an atomic final assignment override for the day gate.
type StudentDayChange struct {
	Lesson int32
	To     engine.Assignment
}
type studentDayKey struct {
	group int32
	day   domain.Day
}

// StudentDayGate is a read-only index for one immutable exact-semester
// draft and the default hard rules. It checks only StudentDailyLimit.
// All survivors, including unknown/unsupported checks, need native validation.
// The caller must not mutate the referenced Problem (shared solver metadata).
type StudentDayGate struct {
	p         *engine.Problem
	old       []engine.Assignment
	groups    [][]int32
	byDay     map[studentDayKey][]int32
	supported bool
}

// NewStudentDayGate indexes an exact-week schedule for incremental student daily-limit checks.
func NewStudentDayGate(s *engine.Schedule) *StudentDayGate {
	g := new(StudentDayGate)
	if s == nil || s.P == nil || s.Semester == nil || len(s.Semester.Plans) != len(s.P.Lessons) {
		return g
	}
	g.p = s.P
	g.old = slices.Clone(s.Assignments())
	c := checker{p: s.P}
	g.byDay = make(map[studentDayKey][]int32)
	g.groups = make([][]int32, len(g.old))
	for i, a := range g.old {
		l := int32(i)
		g.groups[i] = c.lessonGroups(l)
		if !a.Placed {
			continue
		}
		if !g.validDayAssignment(a) {
			return g
		}
		for _, group := range g.groups[i] {
			k := studentDayKey{group, a.Slot.Day}
			g.byDay[k] = append(g.byDay[k], l)
		}
	}
	// If the source already has this violation, do not reinterpret whether
	// an existing case should be preserved or removed. Defer to native checks.
	get := func(l int32) engine.Assignment { return g.old[l] }
	for key, entries := range g.byDay {
		if g.overLimit(key.group, entries, get) {
			return g
		}
	}
	g.supported = true
	return g
}

func (g *StudentDayGate) validDayAssignment(a engine.Assignment) bool {
	if !a.Placed {
		return true
	}
	return a.Weeks != 0 && a.Weeks&^engine.AllWeeks == 0 && int(a.Slot.Day) < int(g.p.Grid.Days) &&
		a.Slot.Period > 0 && int(a.Slot.Period)+a.Length()-1 <= int(g.p.Grid.PeriodsPerDay)
}

// Check returns whether the full atomic final state violates StudentDailyLimit;
// unsupported inputs (legacy, already-invalid source, ambiguous changes) are not
// rejected and must be checked by the caller's normal authoritative validator.
func (g *StudentDayGate) Check(changes []StudentDayChange) (reject, supported bool) {
	if g == nil || !g.supported || len(changes) == 0 {
		return false, false
	}
	// Solver batches are 1–3 changes. Duplicates last-win in move.Apply, but
	// intentionally fall back to native rather than guessing malformed batches.
	const maxChanges = 16
	if len(changes) > maxChanges {
		return false, false
	}
	for i, c := range changes {
		if c.Lesson < 0 || int(c.Lesson) >= len(g.old) || !g.validDayAssignment(c.To) {
			return false, false
		}
		for _, prev := range changes[:i] {
			if prev.Lesson == c.Lesson {
				return false, false
			}
		}
	}
	get := func(l int32) engine.Assignment {
		for _, c := range changes {
			if c.Lesson == l {
				return c.To
			}
		}
		return g.old[l]
	}
	// An existing compliant scope can only become overfull via a placed
	// addition/change. Remove-only scopes are monotone; check each modified
	// destination with *all* removals and additions already reflected.
	var stack [16]studentDayKey
	keys := stack[:0]
	for _, c := range changes {
		a := c.To
		if !a.Placed {
			continue
		}
		b := g.old[c.Lesson]
		if b.Placed && b.Slot.Day == a.Slot.Day && b.Weeks == a.Weeks && b.Length() == a.Length() {
			continue
		}
		for _, group := range g.groups[c.Lesson] {
			k := studentDayKey{group, a.Slot.Day}
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	var scratch [32]int32
	for _, k := range keys {
		entries := scratch[:0]
		// Old day list projected through the final transaction, then new arrivals.
		for _, l := range g.byDay[k] {
			if a := get(l); a.Placed && a.Slot.Day == k.day {
				entries = append(entries, l)
			}
		}
		for _, c := range changes {
			old := g.old[c.Lesson]
			if c.To.Placed && c.To.Slot.Day == k.day && (!old.Placed || old.Slot.Day != k.day) && slices.Contains(g.groups[c.Lesson], k.group) {
				entries = append(entries, c.Lesson)
			}
		}
		if g.overLimit(k.group, entries, get) {
			return true, true
		}
	}
	return false, true
}

func (g *StudentDayGate) overLimit(group int32, entries []int32, get func(int32) engine.Assignment) bool {
	if len(entries) < 2 {
		return false
	}
	// Exact native fast bound: if even counting all classes (including sibling
	// units and different weeks) cannot exceed either limit, no witness exists.
	total := 0
	var disciplineIDs [4]int32
	var disciplineCounts [4]int
	used := 0
	maybe := false
	for _, l := range entries {
		a := get(l)
		total += a.Length()
		if total > studentDailyPairs {
			maybe = true
			break
		}
		d := g.p.Lessons[l].Discipline
		// At most six one-period lessons; fixed inline storage covers the small
		// case, and possible untracked disciplines use the safe full check.
		idx := slices.Index(disciplineIDs[:used], d)
		if idx < 0 {
			if used == len(disciplineIDs) {
				maybe = true
				break
			}
			idx = used
			used++
			disciplineIDs[idx] = d
		}
		disciplineCounts[idx] += a.Length()
		if disciplineCounts[idx] > studentSubjectDailyPairs {
			maybe = true
			break
		}
	}
	if !maybe {
		return false
	}
	c := checker{p: g.p}
	var scratch [32]int32
	for _, l := range entries {
		a := get(l)
		sameDay := scratch[:0]
		for _, o := range entries {
			if o != l && a.Weeks&get(o).Weeks != 0 && c.audiencesOverlapIn(l, o, group) {
				sameDay = append(sameDay, o)
			}
		}
		if len(dailyLimitWith(g.p, get, l, a, group, sameDay)) > 0 {
			return true
		}
	}
	return false
}
