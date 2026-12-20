package hard_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/move"
)

func studentDayFixture(t testing.TB) *engine.Schedule {
	t.Helper()
	in := engine.Input{Grid: domain.Grid{Days: 5, PeriodsPerDay: 8},
		Buildings: []engine.Building{{ID: 1, Name: "only building"}},
		Groups:    []engine.Group{{ID: 1, Name: "S1", Size: 10}, {ID: 2, Name: "S2", Size: 10}},
		Rooms:     []engine.RoomInput{{ID: 1, Name: "A", Building: 1, Capacity: 30}},
	}
	for i := 1; i <= 4; i++ {
		in.Disciplines = append(in.Disciplines, engine.Discipline{ID: domain.DisciplineID(i), Name: fmt.Sprintf("D%d", i)})
	}
	for i := range 14 {
		id := i + 1
		in.Teachers = append(in.Teachers, engine.TeacherInput{ID: domain.TeacherID(id), Name: fmt.Sprintf("T%d", id)})
		audience := domain.Audience{domain.WholeGroup(1)}
		switch i {
		case 5, 10:
			audience = domain.Audience{domain.Subgroup(1, "lang", 1)}
		case 6, 11:
			audience = domain.Audience{domain.Subgroup(1, "lang", 2)}
		case 7:
			audience = domain.Audience{domain.Subgroup(1, "lab", 1)}
		case 8:
			audience = domain.Audience{domain.Subgroup(1, "lab", 2)}
		case 9:
			audience = domain.Audience{domain.WholeGroup(1), domain.WholeGroup(2)}
		case 13:
			audience = domain.Audience{domain.WholeGroup(2)}
		}
		subject := domain.DisciplineID(i%4 + 1)
		if i == 5 || i == 6 {
			subject = 1
		}
		in.Lessons = append(in.Lessons, engine.LessonInput{ID: domain.LessonID(id), Item: int64(id), Discipline: subject, Teacher: domain.TeacherID(id), Audience: audience, Kind: "seminar", SemesterHours: 4})
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	e, err := engine.BuildSemester(p, engine.SemesterConfig{Weeks: []int{1, 2, 5}, FirstCycle: "A"})
	if err != nil {
		t.Fatal(err)
	}
	s.Semester = e
	return s
}

func dayAssignment(d domain.Day, period, length uint8, weeks uint64) engine.Assignment {
	return engine.Assignment{Placed: true, Slot: domain.Slot{Day: d, Period: period}, Room: 0, Duration: length, Weeks: weeks}
}
func setDay(t testing.TB, s *engine.Schedule, l int32, d domain.Day, p, n uint8, w uint64) {
	t.Helper()
	if err := s.Set(l, dayAssignment(d, p, n, w)); err != nil {
		t.Fatal(err)
	}
}
func nativeDaily(t testing.TB, s *engine.Schedule, cs []hard.StudentDayChange) bool {
	t.Helper()
	clone := s.Clone()
	if len(cs) > 0 {
		m := move.Move{Changes: make([]move.Change, len(cs))}
		for i, c := range cs {
			m.Changes[i] = move.Change{Lesson: c.Lesson, To: c.To}
		}
		if _, err := move.Apply(clone, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range hard.Check(clone, nil) {
		if v.Rule == hard.StudentDailyLimit && v.Strictness == hard.Hard {
			return true
		}
	}
	return false
}

func TestStudentDayGateAtomicWeeksDurationAndMembership(t *testing.T) {
	s := studentDayFixture(t)
	// Up to six pairs in teaching week 5 on Monday. Three disciplines split
	// across four independent blocks. Scenario cuts a pair from the outgoing
	// assignment before the incoming pair is counted.
	setDay(t, s, 0, domain.Monday, 1, 2, 16)
	setDay(t, s, 1, domain.Monday, 3, 2, 16)
	setDay(t, s, 2, domain.Monday, 5, 2, 16)
	setDay(t, s, 3, domain.Tuesday, 1, 1, 16)
	setDay(t, s, 4, domain.Wednesday, 1, 1, 1)
	// Two siblings in the same division must never be combined: both share
	// subject of lesson 0, but occupy distinct subpopulation branches.
	setDay(t, s, 5, domain.Thursday, 1, 2, 1)
	setDay(t, s, 6, domain.Thursday, 3, 2, 1)
	original := s.Clone().Assignments()
	gate := hard.NewStudentDayGate(s)
	cases := []struct {
		name string
		ch   []hard.StudentDayChange
		bad  bool
	}{
		{"exact-week-total", []hard.StudentDayChange{{Lesson: 3, To: dayAssignment(domain.Monday, 7, 1, 16)}}, true},
		{"different-week", []hard.StudentDayChange{{Lesson: 3, To: dayAssignment(domain.Monday, 7, 1, 2)}}, false},
		{"atomic remove and add", []hard.StudentDayChange{{Lesson: 3, To: dayAssignment(domain.Monday, 7, 1, 16)}, {Lesson: 2, To: dayAssignment(domain.Tuesday, 1, 2, 16)}}, false},
		{"one-discipline exceeds three", []hard.StudentDayChange{{Lesson: 4, To: dayAssignment(domain.Thursday, 5, 2, 1)}}, true},
		{"sibling divisions remain disjoint", []hard.StudentDayChange{{Lesson: 7, To: dayAssignment(domain.Thursday, 6, 1, 1)}}, false},
		{"whole-group incoming reaches both", []hard.StudentDayChange{{Lesson: 0, To: dayAssignment(domain.Thursday, 5, 2, 1)}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ok := gate.Check(c.ch)
			expected := nativeDaily(t, s, c.ch)
			if !ok || a != c.bad || a != expected {
				t.Fatalf("gate reject=%v supported=%v authoritative=%v expected=%v", a, ok, expected, c.bad)
			}
		})
	}
	if !reflect.DeepEqual(original, s.Assignments()) {
		t.Fatal("gate mutated frozen schedule")
	}
	if a, ok := gate.Check([]hard.StudentDayChange{{Lesson: 1, To: engine.Assignment{}}, {Lesson: 1, To: engine.Assignment{}}}); a || ok {
		t.Fatal("malformed duplicate must fall back")
	}
	bad := s.Clone()
	setDay(t, bad, 3, domain.Monday, 7, 1, 16)
	if a, ok := hard.NewStudentDayGate(bad).Check(cases[0].ch); a || ok {
		t.Fatal("preexisting daily limit must fall back")
	}
	bare := engine.NewSchedule(s.P)
	if a, ok := hard.NewStudentDayGate(bare).Check(cases[0].ch); a || ok {
		t.Fatal("legacy must fall back")
	}
}

func proveStudentDayGate(t *testing.T, seed uint64, rounds int) {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed^0x918a4bf2))
	s := studentDayFixture(t)
	original := s.Clone().Assignments()
	for i := range rounds {
		b := s.Clone()
		for l := range 6 {
			d := domain.Day(rng.IntN(5))
			w := []uint64{1, 2, 16, 3, 17, 18, 19}[rng.IntN(7)]
			setDay(t, b, int32(l), d, uint8(rng.IntN(6)+1), uint8(rng.IntN(2)+1), w)
		}
		if nativeDaily(t, b, nil) {
			continue
		}
		g := hard.NewStudentDayGate(b)
		hs := make([]hard.StudentDayChange, 0, 3)
		for j := range 1 + rng.IntN(3) {
			l := int32((i + j) % 14)
			a := dayAssignment(domain.Day(rng.IntN(5)), uint8(rng.IntN(6)+1), uint8(rng.IntN(2)+1), []uint64{1, 2, 16, 3, 17, 18, 19}[rng.IntN(7)])
			if rng.IntN(5) == 0 {
				a = engine.Assignment{}
			}
			hs = append(hs, hard.StudentDayChange{Lesson: l, To: a})
		}
		rejected, ok := g.Check(hs)
		if expected := nativeDaily(t, b, hs); !ok || rejected != expected {
			t.Fatalf("seed=%d round=%d changes=%+v gate=%v,%v expected=%v", seed, i, hs, rejected, ok, expected)
		}
	}
	if !reflect.DeepEqual(s.Assignments(), original) {
		t.Fatal("gate mutated frozen source")
	}
}

func TestStudentDayGateDifferential(t *testing.T) { proveStudentDayGate(t, 17, 750) }
func FuzzStudentDayGateDifferential(f *testing.F) {
	f.Add(uint64(201))
	f.Add(uint64(87))
	f.Add(uint64(0))
	f.Fuzz(func(t *testing.T, seed uint64) { proveStudentDayGate(t, seed, 12) })
}

func BenchmarkStudentDayGateVsNative(b *testing.B) {
	s := studentDayFixture(b)
	setDay(b, s, 0, domain.Monday, 1, 2, 16)
	setDay(b, s, 1, domain.Monday, 3, 2, 16)
	setDay(b, s, 2, domain.Monday, 5, 2, 16)
	g := hard.NewStudentDayGate(s)
	// Same two fixed proposals; include both overload and safe different week.
	cs := [][]hard.StudentDayChange{
		{{Lesson: 3, To: dayAssignment(domain.Monday, 7, 1, 16)}},
		{{Lesson: 3, To: dayAssignment(domain.Monday, 7, 1, 2)}},
	}
	b.Run("gate", func(b *testing.B) {
		b.ReportAllocs()
		for i := range b.N {
			if bad, ok := g.Check(cs[i%2]); !ok || bad != (i%2 == 0) {
				b.Fatalf("gate %v,%v", bad, ok)
			}
		}
	})
	b.Run("clone_apply_authoritative", func(b *testing.B) {
		b.ReportAllocs()
		for i := range b.N {
			if nativeDaily(b, s, cs[i%2]) != (i%2 == 0) {
				b.Fatal("native rule mismatch")
			}
		}
	})
	b.Run("gate_index_only", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if g := hard.NewStudentDayGate(s); g == nil {
				b.Fatal("missing index")
			}
		}
	})
}
