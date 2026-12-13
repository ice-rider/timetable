package engine

import (
	"fmt"
	"math/bits"
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

// SemesterConfig is the reviewed local input for exact-week generation.
// Rules can describe a teacher, a group, a curriculum item, or an intersection of them.
type SemesterConfig struct {
	Weeks             []int                      `json:"weeks"`
	FirstCycle        string                     `json:"first_cycle"`
	Rules             []SlotRule                 `json:"rules,omitempty"`
	Fixed             []FixedLesson              `json:"fixed,omitempty"`
	RoomEquipment     map[domain.RoomID][]string `json:"room_equipment,omitempty"`
	RequiredEquipment map[int64][]string         `json:"required_equipment,omitempty"`
	PartTime          []domain.TeacherID         `json:"part_time,omitempty"`
	Alternating       [][2]int64                 `json:"alternating,omitempty"`
	StandaloneLabs    []int64                    `json:"standalone_labs,omitempty"`
}

type SlotRule struct {
	Room      domain.RoomID `json:"room_id,omitempty"`
	roomIndex int32
	Teacher   domain.TeacherID `json:"teacher_id,omitempty"`
	Group     domain.GroupID   `json:"group_id,omitempty"`
	Item      int64            `json:"item_id,omitempty"`
	Days      []string         `json:"days,omitempty"`
	Periods   []uint8          `json:"periods,omitempty"`
	Weeks     []int            `json:"weeks,omitempty"`
	Policy    string           `json:"policy,omitempty"`
	Exception bool             `json:"exception,omitempty"`
	Allow     bool             `json:"allow"`
}

type FixedLesson struct {
	Kind   string          `json:"kind,omitempty"`
	Lesson domain.LessonID `json:"lesson_id"`
	Day    string          `json:"day"`
	Period uint8           `json:"period"`
	Room   domain.RoomID   `json:"room_id"`
	Weeks  []int           `json:"weeks"`
}

type Recurrence struct {
	Weeks  uint64
	Parity domain.Parity
}

type LessonPlan struct {
	EventKind  string
	Duration   uint8
	Hours      int
	Recurrence []Recurrence
	Partner    domain.LessonID
	Fixed      *Assignment
	Rules      []SlotRule
	Rooms      []int32
}

type Semester struct {
	Config   SemesterConfig
	Mask     uint64
	Plans    []LessonPlan
	Cycles   []uint64
	MoreDays map[domain.TeacherID]bool
}

func weekMask(weeks []int) (uint64, error) {
	var mask uint64
	for _, week := range weeks {
		if week < 1 || week > 52 || mask&(1<<(week-1)) != 0 {
			return 0, fmt.Errorf("invalid or repeated teaching week %d", week)
		}
		mask |= 1 << (week - 1)
	}
	return mask, nil
}

func (s *Semester) pattern(first, step int) Recurrence {
	var r Recurrence
	for i := first; i < len(s.Config.Weeks); i += step {
		r.Weeks |= 1 << (s.Config.Weeks[i] - 1)
	}
	if step%2 == 0 {
		r.Parity = domain.OddWeek
		if (first%2 == 1) != (s.Config.FirstCycle == "B") {
			r.Parity = domain.EvenWeek
		}
	}
	return r
}

// spreadWeeks chooses an exact number of teaching weeks across the semester.
// The week mask, rather than a weekly/biweekly approximation, is authoritative.
func (s *Semester) spreadWeeks(count, offset int) Recurrence {
	var r Recurrence
	if count <= 0 || count > len(s.Config.Weeks) {
		return r
	}
	for k := range count {
		index := (k*len(s.Config.Weeks) + offset) / count
		if index >= len(s.Config.Weeks) {
			index = len(s.Config.Weeks) - 1
		}
		r.Weeks |= 1 << (s.Config.Weeks[index] - 1)
	}
	r.Parity = domain.EveryWeek
	return r
}

func BuildSemester(p *Problem, cfg SemesterConfig) (*Semester, error) {
	mask, err := weekMask(cfg.Weeks)
	if err != nil || mask == 0 || !slices.IsSorted(cfg.Weeks) || (cfg.FirstCycle != "A" && cfg.FirstCycle != "B") {
		return nil, fmt.Errorf("calendar requires sorted teaching weeks in 1..52 and first_cycle A or B")
	}
	s := &Semester{Config: cfg, Mask: mask, Plans: make([]LessonPlan, len(p.Lessons))}
	for i, week := range cfg.Weeks {
		if i%2 == 0 {
			s.Cycles = append(s.Cycles, 0)
		}
		s.Cycles[len(s.Cycles)-1] |= 1 << (week - 1)
	}
	byItem := map[int64][]int32{}
	var itemOrder []int64
	for i, l := range p.Lessons {
		if _, ok := byItem[l.Item]; !ok {
			itemOrder = append(itemOrder, l.Item)
		}
		byItem[l.Item] = append(byItem[l.Item], int32(i))
	}
	for _, rule := range cfg.Rules {
		if err := validateSlotRule(p, rule, mask, byItem); err != nil {
			return nil, err
		}
	}
	for i, f := range cfg.Fixed {
		idx, ok := p.LessonIndex(f.Lesson)
		r, hasRoom := p.RoomIndex(f.Room)
		if ok && !p.Lessons[idx].RequiresRoom() {
			r, hasRoom = None, f.Room == 0
		}
		day, dayErr := domain.ParseDay(f.Day)
		weeks, weekErr := weekMask(f.Weeks)
		if !ok || !hasRoom || dayErr != nil || weekErr != nil || weeks == 0 || weeks&^mask != 0 || s.Plans[idx].Fixed != nil {
			return nil, fmt.Errorf("invalid fixed event %d", i+1)
		}
		parity := domain.EveryWeek
		for phase := range 2 {
			pattern := s.pattern(phase, 2)
			if weeks&^pattern.Weeks == 0 {
				parity = pattern.Parity
				break
			}
		}
		if !slices.Contains([]string{"", "pe", "curator"}, f.Kind) {
			return nil, fmt.Errorf("invalid fixed event kind at index %d", i+1)
		}
		s.Plans[idx].EventKind = f.Kind
		s.Plans[idx].Fixed = &Assignment{Placed: true, Pinned: true, Slot: domain.Slot{Day: day, Period: f.Period, Parity: parity}, Room: r, Weeks: weeks}
	}
	type labKey struct {
		group, division, discipline int32
		teachers                    string
	}
	type labParts struct{ one, two []int32 }
	labs := map[labKey]labParts{}
	var labOrder []labKey
	for _, item := range itemOrder {
		list := byItem[item]
		first := &p.Lessons[list[0]]
		if first.SemesterHours <= 0 {
			return nil, fmt.Errorf("curriculum item %d has no exact semester hours", item)
		}
		lab := first.Kind == "lab"
		if lab && first.SemesterHours <= 72 {
			slices.SortFunc(list, func(a, b int32) int { return p.Lessons[a].Sequence - p.Lessons[b].Sequence })
			for _, l := range list[1:] {
				if s.Plans[l].Fixed != nil {
					return nil, fmt.Errorf("fixed event refers to an unused legacy projection of item %d", item)
				}
			}
			list = list[:1]
		}
		duration := 1
		if lab && first.SemesterHours%4 == 0 {
			duration = 2
		}
		if first.SemesterHours%(2*duration) != 0 {
			return nil, fmt.Errorf("curriculum item %d has %d hours, not divisible by a %d-pair block", item, first.SemesterHours, duration)
		}
		sessions := first.SemesterHours / (2 * duration)
		if sessions > len(cfg.Weeks)*len(list) {
			return nil, fmt.Errorf("curriculum item %d needs more blocks than the calendar has", item)
		}
		var scheduled int
		for position, i := range list {
			plan := &s.Plans[i]
			l := p.Lessons[i]
			_ = l
			plan.Duration = uint8(duration)
			blocks := sessions / len(list)
			if position < sessions%len(list) {
				blocks++
			}
			if blocks == 0 {
				plan.Duration = 0
				continue
			}
			if plan.Fixed != nil {
				plan.Fixed.Duration = plan.Duration
				plan.Recurrence = []Recurrence{{plan.Fixed.Weeks, plan.Fixed.Slot.Parity}}
				plan.Hours = 2 * int(plan.Duration) * bits.OnesCount64(plan.Fixed.Weeks)
			} else {
				plan.Hours = 2 * duration * blocks
				if lab && first.SemesterHours == 16 && len(cfg.Weeks) >= 16 {
					for phase, parity := range []domain.Parity{domain.OddWeek, domain.EvenWeek} {
						var r Recurrence
						for k := range blocks {
							r.Weeks |= 1 << (cfg.Weeks[phase*2+k*4] - 1)
						}
						r.Parity = parity
						plan.Recurrence = append(plan.Recurrence, r)
					}
				} else {
					plan.Recurrence = []Recurrence{s.spreadWeeks(blocks, position)}
				}
			}
			scheduled += plan.Hours
			for _, rule := range cfg.Rules {
				if rule.matches(p, l) {
					if rule.Room != 0 {
						rule.roomIndex, _ = p.RoomIndex(rule.Room)
					}
					plan.Rules = append(plan.Rules, rule)
				}
			}
			for _, r := range l.Rooms {
				if p.Rooms[r].Capacity >= l.Size && equipmentFits(cfg, &p.Rooms[r], item) {
					plan.Rooms = append(plan.Rooms, r)
				}
			}
		}
		if scheduled != first.SemesterHours {
			return nil, fmt.Errorf("calendar schedules %d of %d academic hours for curriculum item %d", scheduled, first.SemesterHours, item)
		}
		if lab && first.SemesterHours == 16 && len(first.Units) == 1 {
			u := p.Units[first.Units[0]]
			if u.Division == None || u.Part < 1 || u.Part > 2 {
				continue
			}
			k := labKey{u.Group, u.Division, first.Discipline, fmt.Sprint(first.Teachers)}
			entry, ok := labs[k]
			if !ok {
				labOrder = append(labOrder, k)
			}
			if u.Part == 1 {
				entry.one = append(entry.one, list[0])
			} else {
				entry.two = append(entry.two, list[0])
			}
			labs[k] = entry
		}
	}
	manual := map[int64]int64{}
	confirmed := map[int64]bool{}
	for _, pair := range cfg.Alternating {
		a, b := pair[0], pair[1]
		if a == b || manual[a] != 0 || manual[b] != 0 {
			return nil, fmt.Errorf("repeated manual alternating item")
		}
		manual[a], manual[b] = b, a
	}
	link := func(a, b int32) error {
		x, y := &s.Plans[a], &s.Plans[b]
		if x.Fixed != nil || y.Fixed != nil {
			return fmt.Errorf("fixed event cannot be an alternating lab")
		}
		x.Partner, y.Partner = p.Lessons[b].ID, p.Lessons[a].ID
		x.Recurrence = slices.DeleteFunc(x.Recurrence, func(r Recurrence) bool { return r.Parity != domain.OddWeek })
		y.Recurrence = slices.DeleteFunc(y.Recurrence, func(r Recurrence) bool { return r.Parity != domain.EvenWeek })
		if len(x.Recurrence) == 0 || len(y.Recurrence) == 0 {
			return fmt.Errorf("calendar does not fit both alternating subgroups")
		}
		return nil
	}
	for _, k := range labOrder {
		entry := labs[k]
		var one, two []int32
		for _, a := range entry.one {
			item := p.Lessons[a].Item
			if other := manual[item]; other != 0 {
				for _, b := range entry.two {
					if p.Lessons[b].Item == other {
						if err := link(a, b); err != nil {
							return nil, err
						}
						confirmed[item], confirmed[other] = true, true
					}
				}
			} else if !slices.Contains(cfg.StandaloneLabs, item) {
				one = append(one, a)
			}
		}
		for _, b := range entry.two {
			item := p.Lessons[b].Item
			if manual[item] == 0 && !slices.Contains(cfg.StandaloneLabs, item) {
				two = append(two, b)
			}
		}
		if len(one)*len(two) > 1 {
			ids := make([]int64, 0, len(one)+len(two))
			for _, l := range slices.Concat(one, two) {
				ids = append(ids, p.Lessons[l].Item)
			}
			return nil, fmt.Errorf("ambiguous alternating labs, review curriculum items %v", ids)
		}
		if len(one) == 1 && len(two) == 1 {
			if err := link(one[0], two[0]); err != nil {
				return nil, err
			}
		}
	}
	if len(confirmed) != len(manual) {
		return nil, fmt.Errorf("manual alternating pair does not match eligible subgroups")
	}
	return s, nil
}

func equipmentFits(cfg SemesterConfig, room *Room, item int64) bool {
	if len(cfg.RequiredEquipment[item]) == 0 {
		return true
	}
	inventory := room.Equipment
	if override, ok := cfg.RoomEquipment[room.ID]; ok {
		inventory = domain.NormalizeEquipment(override)
	}
	for _, requirement := range domain.NormalizeEquipment(cfg.RequiredEquipment[item]) {
		if !slices.Contains(inventory, requirement) {
			return false
		}
	}
	return true
}

func validateSlotRule(p *Problem, rule SlotRule, calendar uint64, items map[int64][]int32) error {
	if rule.Room != 0 {
		if _, ok := p.RoomIndex(rule.Room); !ok {
			return fmt.Errorf("slot rule refers to an unknown room")
		}
	}
	if rule.Exception && rule.Policy == "" {
		return fmt.Errorf("slot exception requires a named policy")
	}
	weeks, err := weekMask(rule.Weeks)
	if err != nil || weeks&^calendar != 0 {
		return fmt.Errorf("slot rule contains weeks outside the calendar")
	}
	if rule.Teacher != 0 && !slices.ContainsFunc(p.Teachers, func(t Teacher) bool { return t.ID == rule.Teacher }) ||
		rule.Group != 0 && !slices.ContainsFunc(p.Groups, func(g Group) bool { return g.ID == rule.Group }) ||
		rule.Item != 0 && len(items[rule.Item]) == 0 {
		return fmt.Errorf("slot rule refers to an unknown teacher, group or item")
	}
	for _, d := range rule.Days {
		day, err := domain.ParseDay(d)
		if err != nil || uint8(day) >= p.Grid.Days {
			return fmt.Errorf("invalid slot rule day %q", d)
		}
	}
	for _, pp := range rule.Periods {
		if pp == 0 || pp > p.Grid.PeriodsPerDay {
			return fmt.Errorf("invalid slot rule period %d", pp)
		}
	}
	return nil
}

func (r SlotRule) matches(p *Problem, l Lesson) bool {
	return (r.Item == 0 || r.Item == l.Item) &&
		(r.Teacher == 0 || p.HasTeacher(&l, r.Teacher)) &&
		(r.Group == 0 || slices.ContainsFunc(l.Units, func(u int32) bool { return p.Groups[p.Units[u].Group].ID == r.Group }))
}

// Allows checks each period in the block. Rules with Allow restrict the lesson
// to the listed times. A rule scoped to particular weeks leaves other weeks free.
func (l LessonPlan) Allows(a Assignment) bool {
	if a.Slot.Day > domain.Saturday && l.Fixed == nil {
		return false
	}
	for _, r := range l.Rules {
		if r.Exception || r.Room != 0 && r.roomIndex != a.Room {
			continue
		}
		weeks := r.coveredWeeks(a.Weeks)
		if weeks == 0 {
			continue
		}
		for period := int(a.Slot.Period); period < int(a.Slot.Period)+a.Length(); period++ {
			if r.matchesTime(a.Slot.Day, uint8(period)) == r.Allow {
				continue
			}
			for _, exception := range l.Rules {
				if exception.Exception && (exception.Room == 0 || exception.roomIndex == a.Room) && exception.Policy == r.Policy && r.Policy != "" && exception.matchesTime(a.Slot.Day, uint8(period)) {
					weeks &^= exception.coveredWeeks(a.Weeks)
				}
			}
			if weeks != 0 {
				return false
			}
			weeks = r.coveredWeeks(a.Weeks)
		}
	}
	return true
}

func (r SlotRule) coveredWeeks(weeks uint64) uint64 {
	if len(r.Weeks) == 0 {
		return weeks
	}
	mask, _ := weekMask(r.Weeks)
	return mask & weeks
}

func (r SlotRule) matchesTime(day domain.Day, period uint8) bool {
	return (len(r.Days) == 0 || slices.Contains(r.Days, day.String())) &&
		(len(r.Periods) == 0 || slices.Contains(r.Periods, period))
}

func (l LessonPlan) Assignment(slot domain.Slot, room int32, r Recurrence) Assignment {
	slot.Parity = r.Parity
	return Assignment{Placed: true, Slot: slot, Room: room, Weeks: r.Weeks, Duration: l.Duration, AlternatingWith: l.Partner}
}

// SemesterSnapshot preserves the rule inputs and the four-day feasibility decisions.
type SemesterSnapshot struct {
	MissingReasons map[domain.LessonID]string `json:"missing_reasons,omitempty"`
	Config         SemesterConfig             `json:"config"`
	MoreDays       map[domain.TeacherID]bool  `json:"more_days,omitempty"`
}
