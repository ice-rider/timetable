package soft

import (
	"math/rand/v2"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/enginetest"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
)

// Fixture: one group G (30 students, english 1/2), teachers T1 (undesired Friday 7) and T2,
// rooms in building A (hall 100 seats, sem 30) and B (sem 30, lab 15).
const (
	hallA int32 = iota
	semA
	semB
	labB
)

func fixture(t *testing.T, lessons ...engine.LessonInput) *engine.Problem {
	t.Helper()
	in := engine.Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []engine.Building{{ID: 1, Name: "A"}, {ID: 2, Name: "B"}},
		Rooms: []engine.RoomInput{
			{ID: 1, Name: "A-hall", Building: 1, Type: "lecture", Capacity: 100},
			{ID: 2, Name: "A-sem", Building: 1, Type: "seminar", Capacity: 30},
			{ID: 3, Name: "B-sem", Building: 2, Type: "seminar", Capacity: 30},
			{ID: 4, Name: "B-lab", Building: 2, Type: "lab", Capacity: 15,
				Avail: []engine.SlotAvailability{{Slot: slot(domain.Monday, 3), Status: engine.Undesired}}},
		},
		Teachers: []engine.TeacherInput{
			{ID: 1, Name: "T1", Avail: []engine.SlotAvailability{{Slot: slot(domain.Friday, 7), Status: engine.Undesired}}},
			{ID: 2, Name: "T2"},
		},
		Groups:      []engine.Group{{ID: 1, Name: "G", Size: 30}},
		Disciplines: []engine.Discipline{{ID: 1, Name: "D"}},
		Lessons:     lessons,
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func lesson(id int64, item int64, teacher domain.TeacherID, roomType string, aud ...domain.Member) engine.LessonInput {
	if len(aud) == 0 {
		aud = domain.Audience{domain.WholeGroup(1)}
	}
	return engine.LessonInput{
		ID: domain.LessonID(id), Item: item, Discipline: 1, Kind: roomType, Teacher: teacher, RoomType: roomType,
		Audience: aud,
	}
}

func slot(d domain.Day, period uint8) domain.Slot { return domain.Slot{Day: d, Period: period} }

func place(t *testing.T, s *engine.Schedule, l int32, sl domain.Slot, room int32) {
	t.Helper()
	if err := s.Place(l, sl, room); err != nil {
		t.Fatal(err)
	}
}

// check compares the full breakdown with expected non-zero criteria.
func check(t *testing.T, s *engine.Schedule, want map[Criterion]int) {
	t.Helper()
	got := New(s.P).Full(s)
	for c := range NumCriteria {
		if got[c] != want[c] {
			t.Errorf("%s = %d, want %d", c.Key(), got[c], want[c])
		}
	}
}

func TestGapsAndCompactness(t *testing.T) {
	// Group G: periods 2 and 5 on Tuesday → 2 gaps for the group; T1 teaches both → 2 gaps;
	// both lessons isolated → 2 curriculum-compactness points (every week → counted per week).
	p := fixture(t, lesson(1, 1, 1, "seminar"), lesson(2, 2, 1, "seminar"))
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Tuesday, 2), semA)
	place(t, s, 1, slot(domain.Tuesday, 5), semA)
	check(t, s, map[Criterion]int{
		Gaps:                  (2 + 2) * 2, // group + teacher, odd + even week
		CurriculumCompactness: 2 * 2,
		TeacherCompactness:    1 * 2, // one teaching day per week
		RoomCount:             1,
	})

	if got := New(p).GapLessons(s, true); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("gap targets = %v", got)
	}
	// Adjacent lessons: no gaps, not isolated.
	place(t, s, 1, slot(domain.Tuesday, 3), semA)
	check(t, s, map[Criterion]int{TeacherCompactness: 2, RoomCount: 1})
	if got := New(p).GapLessons(s, true); len(got) != 0 {
		t.Fatalf("adjacent lessons returned gap targets: %v", got)
	}
}

func TestSubgroupGapsIncludeSharedScheduleAndOwnLessons(t *testing.T) {
	p := fixture(t,
		lesson(1, 1, 1, "seminar", domain.Subgroup(1, "english", 1)),
		lesson(2, 2, 2, "seminar", domain.Subgroup(1, "english", 2)),
		lesson(3, 3, 1, "seminar", domain.Subgroup(1, "english", 1)),
		lesson(4, 4, 2, "seminar", domain.Subgroup(1, "english", 2)),
	)
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Tuesday, 1), semA)
	place(t, s, 1, slot(domain.Tuesday, 2), semA)
	place(t, s, 2, slot(domain.Tuesday, 4), semA)
	place(t, s, 3, slot(domain.Tuesday, 5), semA)
	got := New(p).Full(s)
	if got[Gaps] != 10 || got[SubgroupGaps] != 8 {
		t.Fatalf("gaps=%d subgroup gaps=%d", got[Gaps], got[SubgroupGaps])
	}
}

func TestSubgroupGapsIncludeWholeGroupLessons(t *testing.T) {
	p := fixture(t,
		lesson(1, 1, 1, "seminar"),
		lesson(2, 2, 1, "seminar", domain.Subgroup(1, "english", 1)),
		lesson(3, 3, 2, "seminar", domain.Subgroup(1, "english", 2)),
		lesson(4, 4, 2, "seminar"),
	)
	s := engine.NewSchedule(p)
	for i := range 4 {
		place(t, s, int32(i), slot(domain.Tuesday, uint8(i+1)), semA)
	}
	got := New(p).Full(s)
	if got[Gaps] != 0 || got[SubgroupGaps] != 4 {
		t.Fatalf("main gaps %d, subgroup gaps %d", got[Gaps], got[SubgroupGaps])
	}
}

func TestBuildingTransitions(t *testing.T) {
	// G: A (1) → B (2) → A (3): two transitions for the group; T1 teaches 1 and 3 only:
	// A → A, no transition, but a gap.
	p := fixture(t, lesson(1, 1, 1, "seminar"), lesson(2, 2, 2, "seminar"), lesson(3, 3, 1, "seminar"))
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Monday, 1), semA)
	place(t, s, 1, slot(domain.Monday, 2), semB)
	place(t, s, 2, slot(domain.Monday, 3), semA)
	check(t, s, map[Criterion]int{
		BuildingTransitions: 2 * 2,
		Gaps:                1 * 2, // T1 idle in period 2
		TeacherCompactness:  2 * 2, // T1 and T2 each teach one day per week
		RoomStability:       1,     // same group's same-discipline seminar positions use two rooms
		EdgeSlots:           1,     // period 1
		RoomCount:           2,
	})
}

func TestParityWeeks(t *testing.T) {
	// A biweekly lesson (odd) and a weekly one on the same day: gaps only in the odd week.
	bi := lesson(2, 2, 1, "seminar")
	bi.Biweekly = true
	p := fixture(t, lesson(1, 1, 1, "seminar"), bi)
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Tuesday, 2), semA)
	place(t, s, 1, domain.Slot{Day: domain.Tuesday, Period: 4, Parity: domain.OddWeek}, semA)
	check(t, s, map[Criterion]int{
		Gaps:                  1 + 1, // group + teacher, odd week only
		CurriculumCompactness: 2,     // both isolated in the odd week
		TeacherCompactness:    2,
		RoomCount:             1,
	})
}

func TestMinWorkingDaysAndRoomStability(t *testing.T) {
	// Item 1 has three lessons on two days in two rooms.
	p := fixture(t, lesson(1, 1, 1, "seminar"), lesson(2, 1, 1, "seminar"), lesson(3, 1, 1, "seminar"))
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Monday, 2), semA)
	place(t, s, 1, slot(domain.Monday, 3), semB)
	place(t, s, 2, slot(domain.Wednesday, 2), semA)
	check(t, s, map[Criterion]int{
		MinWorkingDays:      1, // 3 lessons, 2 days
		RoomStability:       1, // 2 rooms
		BuildingTransitions: 2 * 2,
		TeacherCompactness:  2 * 2,
		RoomCount:           2,
	})
}

func TestRoomStabilityAcrossLoadPositionsAndCompatibleKinds(t *testing.T) {
	one := lesson(1, 1, 1, "seminar")
	two := lesson(2, 2, 1, "seminar")
	p := fixture(t, one, two)
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Monday, 2), semA)
	place(t, s, 1, slot(domain.Wednesday, 2), semA)
	if got := New(p).Full(s)[RoomStability]; got != 0 {
		t.Fatalf("same room across curriculum positions: stability = %d, want 0", got)
	}
	place(t, s, 1, slot(domain.Wednesday, 2), semB)
	if got := New(p).Full(s)[RoomStability]; got != 1 {
		t.Fatalf("different rooms across curriculum positions: stability = %d, want 1", got)
	}

	one.Kind, two.Kind = "lecture", "practice"
	p = fixture(t, one, two)
	s = engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Monday, 2), semA)
	place(t, s, 1, slot(domain.Wednesday, 2), semB)
	if got := New(p).Full(s)[RoomStability]; got != 1 {
		t.Fatalf("compatible kinds using different rooms: stability = %d, want weak penalty 1", got)
	}

	one.RoomType, two.RoomType = "lecture", "lab"
	one.RequiredEquipment, two.RequiredEquipment = nil, nil
	p = fixture(t, one, two)
	s = engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Monday, 2), hallA)
	place(t, s, 1, slot(domain.Wednesday, 2), labB)
	if got := New(p).Full(s)[RoomStability]; got != 0 {
		t.Fatalf("incompatible lecture/lab rooms: stability = %d, want 0", got)
	}
}

func TestHistoricalPreferenceBreaksEqualQualityRoomTie(t *testing.T) {
	p := fixture(t, lesson(1, 1, 1, "seminar"))
	history := preferences.Aggregate([]preferences.Observation{
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "A-sem"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "A-sem"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "A-sem"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "A-sem"},
		{ActivityID: "1", Day: domain.Monday, Period: 2, Room: "A-sem"},
	})
	evaluator := NewWithHistory(p, history)
	habitual := engine.NewSchedule(p)
	place(t, habitual, 0, slot(domain.Monday, 2), semA)
	alternative := engine.NewSchedule(p)
	place(t, alternative, 0, slot(domain.Monday, 2), semB)

	habitualBreakdown := evaluator.Full(habitual)
	alternativeBreakdown := evaluator.Full(alternative)
	alternative.HistoricalPreferences = history.Clone()
	if got := New(p).Full(alternative.Clone()); got != alternativeBreakdown {
		t.Fatalf("saved snapshot penalty=%v, want original run penalty=%v", got, alternativeBreakdown)
	}

	for criterion := Criterion(0); criterion < NumCriteria; criterion++ {
		if criterion == HistoricalPreferences {
			continue
		}
		if habitualBreakdown[criterion] != alternativeBreakdown[criterion] {
			t.Fatalf("room tie changed nonhistorical criterion %s: habitual=%d alternative=%d", criterion.Key(), habitualBreakdown[criterion], alternativeBreakdown[criterion])
		}
	}
	weights := Weights{}
	weights[HistoricalPreferences] = 1
	if habitualBreakdown.Total(weights) >= alternativeBreakdown.Total(weights) {
		t.Fatalf("equal-quality habitual room cost=%v, alternative=%v", habitualBreakdown.Total(weights), alternativeBreakdown.Total(weights))
	}
}

func TestVUCDayStronglyPenalizesOtherClasses(t *testing.T) {
	p := fixture(t, lesson(1, 1, 1, "seminar"))
	s := engine.NewSchedule(p)
	s.Semester = &engine.Semester{Config: engine.SemesterConfig{VUCDay: "MO"}}
	place(t, s, 0, slot(domain.Monday, 2), semA)
	if got := New(p).Full(s)[Preferences]; got != 20 {
		t.Fatalf("ordinary class on VUC day preference penalty = %d, want 20", got)
	}
	p.Disciplines[0].Name = "Основы военной подготовки"
	if got := New(p).Full(s)[Preferences]; got != 0 {
		t.Fatalf("VUC course on its selected day preference penalty = %d, want 0", got)
	}
}

func TestStudyPeriodProfilesAndEdgeSlotDoNotDoubleCharge(t *testing.T) {
	cases := []struct {
		name, form, level string
		course, period    int
		day               domain.Day
		want              int
	}{
		{"early undergrad neutral", "full_time", "bachelor", 1, 1, domain.Monday, 0},
		{"late undergrad", "full_time", "specialist", 3, 7, domain.Wednesday, 14},
		{"fourth year early", "full_time", "bachelor", 4, 1, domain.Tuesday, 3},
		{"fourth year late", "full_time", "bachelor", 4, 7, domain.Tuesday, 0},
		{"weekday master early", "full_time", "master", 1, 1, domain.Thursday, 30},
		{"weekday master late", "full_time", "master", 2, 6, domain.Friday, 0},
		{"master Saturday neutral", "full_time", "master", 1, 1, domain.Saturday, 0},
		{"older year neutral", "full_time", "bachelor", 5, 1, domain.Monday, 0},
		{"part-time neutral", "part_time", "bachelor", 3, 1, domain.Monday, 0},
		{"correspondence neutral", "correspondence", "specialist", 3, 7, domain.Monday, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := fixture(t, lesson(1, 1, 1, "seminar"))
			p.Groups[0].Course, p.Groups[0].StudyForm, p.Groups[0].EducationLevel = tc.course, tc.form, tc.level
			s := engine.NewSchedule(p)
			place(t, s, 0, slot(tc.day, uint8(tc.period)), semA)
			got := New(p).Full(s)
			if got[StudyPeriod] != tc.want {
				t.Errorf("study period penalty = %d, want %d", got[StudyPeriod], tc.want)
			}
			if got[EdgeSlots] != 0 {
				t.Errorf("edge slot double charged a profiled group: %d", got[EdgeSlots])
			}
		})
	}

	p := fixture(t, lesson(2, 2, 1, "seminar"))
	p.Groups[0].Course, p.Groups[0].StudyForm, p.Groups[0].EducationLevel = 1, "full_time", "bachelor"
	s := engine.NewSchedule(p)
	a := engine.Assignment{Placed: true, Slot: slot(domain.Monday, 6), Room: semA, Duration: 2}
	if err := s.Set(0, a); err != nil {
		t.Fatal(err)
	}
	got := New(p).Full(s)
	if got[StudyPeriod] != 23 || got[EdgeSlots] != 0 {
		t.Fatalf("two-pair block penalties = study %d, edge %d; want 23, 0", got[StudyPeriod], got[EdgeSlots])
	}
}

func TestStudyPeriodMixedStreamUsesStudentComposition(t *testing.T) {
	in := engine.Input{
		Grid:      domain.Grid{Days: 6, PeriodsPerDay: 7},
		Buildings: []engine.Building{{ID: 1, Name: "A"}},
		Rooms:     []engine.RoomInput{{ID: 1, Name: "A-sem", Building: 1, Type: "seminar", Capacity: 40}},
		Teachers:  []engine.TeacherInput{{ID: 1, Name: "T"}},
		Groups: []engine.Group{
			{ID: 1, Name: "full-time", Size: 30, Course: 1, StudyForm: "full_time", EducationLevel: "bachelor"},
			{ID: 2, Name: "part-time", Size: 10, Course: 1, StudyForm: "part_time", EducationLevel: "bachelor"},
		},
		Disciplines: []engine.Discipline{{ID: 1, Name: "D"}},
		Lessons: []engine.LessonInput{{ID: 1, Item: 1, Discipline: 1, Kind: "seminar", Teacher: 1, RoomType: "seminar",
			Audience: domain.Audience{domain.WholeGroup(1), domain.WholeGroup(2)}}},
	}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Tuesday, 7), 0)
	got := New(p).Full(s)
	if got[StudyPeriod] != 11 || got[EdgeSlots] != 0 {
		t.Fatalf("mixed stream penalties = study %d, edge %d; want composition-weighted 11, 0", got[StudyPeriod], got[EdgeSlots])
	}
}

func TestLessonCriteria(t *testing.T) {
	// Lecture of 30 in a 100-seat hall: 70 empty → 7. Friday 7 is undesired for T1 and last.
	// Subgroup lab (english/1 has no size data → group size 30) in the undesired lab slot.
	p := fixture(t, lesson(1, 1, 1, "lecture"), lesson(2, 2, 2, "lab", domain.Subgroup(1, "english", 1)))
	s := engine.NewSchedule(p)
	place(t, s, 0, slot(domain.Friday, 7), hallA)
	place(t, s, 1, slot(domain.Monday, 3), labB)
	check(t, s, map[Criterion]int{
		CapacityWaste:      7,
		EdgeSlots:          1,
		Preferences:        2,
		TeacherCompactness: 2 * 2,
		RoomCount:          2,
	})

	// Unplaced lessons and lessons without a room contribute nothing lesson-level.
	s.Unplace(0)
	place(t, s, 1, slot(domain.Tuesday, 3), engine.None)
	check(t, s, map[Criterion]int{TeacherCompactness: 2})
}

func TestBreakdownArithmetic(t *testing.T) {
	var a, b Breakdown
	a[Gaps], a[EdgeSlots] = 3, 1
	b[Gaps] = 1
	if got := a.Add(b)[Gaps]; got != 4 {
		t.Fatalf("Add = %d", got)
	}
	if got := a.Sub(b)[Gaps]; got != 2 {
		t.Fatalf("Sub = %d", got)
	}
	w := DefaultWeights()
	if got := a.Total(w); got != 3*10+1*2 {
		t.Fatalf("Total = %v", got)
	}
	weighted := a.Weighted(w)
	var sum float64
	for _, v := range weighted {
		sum += v
	}
	if sum != a.Total(w) {
		t.Fatalf("weighted sum %v != total %v", sum, a.Total(w))
	}
}

func TestCriterionKeys(t *testing.T) {
	for c := range NumCriteria {
		got, ok := ParseCriterion(c.Key())
		if !ok || got != c {
			t.Fatalf("round trip %v", c)
		}
	}
	if _, ok := ParseCriterion("nope"); ok {
		t.Fatal("unknown key parsed")
	}
	if NumCriteria.Key() != "criterion_13" {
		t.Fatal("fallback key")
	}
}

// The core property (issue #27): measuring only the scopes a move touches gives exactly the
// change of the full penalty.
func TestIncrementalMatchesFull(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	p, err := engine.NewProblem(enginetest.RandomInput(r, 150))
	if err != nil {
		t.Fatal(err)
	}
	e := New(p)
	s := enginetest.RandomSchedule(r, p)
	full := e.Full(s)

	for i := range 10000 {
		// Move one, two (swap-like) or three lessons at once.
		n := 1 + r.IntN(3)
		type change struct {
			l  int32
			to engine.Assignment
		}
		changes := make([]change, n)
		var ss ScopeSet
		for j := range changes {
			l := int32(r.IntN(len(p.Lessons)))
			to := engine.Assignment{Room: engine.None}
			if r.IntN(10) != 0 {
				to = engine.Assignment{
					Placed: true,
					Slot:   enginetest.RandomSlot(r, p.Lessons[l].Biweekly),
					Room:   enginetest.RandomRoom(r, p, l),
				}
			}
			changes[j] = change{l, to}
			e.AddLesson(&ss, l, s.Assignment(l))
			e.AddLesson(&ss, l, to)
		}

		before := e.Measure(s, &ss)
		for _, c := range changes {
			if !c.to.Placed {
				s.Unplace(c.l)
			} else if err := s.Place(c.l, c.to.Slot, c.to.Room); err != nil {
				t.Fatal(err)
			}
		}
		after := e.Measure(s, &ss)

		newFull := e.Full(s)
		if predicted := full.Add(after.Sub(before)); predicted != newFull {
			t.Fatalf("move %d: incremental %v != full %v", i, predicted, newFull)
		}
		full = newFull
	}
}
