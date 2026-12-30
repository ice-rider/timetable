package engine

import (
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

// SemesterConfig is the reviewed local input for exact-week generation.
// Rules can describe a teacher, a group, a curriculum item, or an intersection of them.
type SemesterConfig struct {
	ExternalPE          []ExternalPEInput                 `json:"external_pe,omitempty"`
	PeriodTimes         []PeriodTime                      `json:"period_times,omitempty"`
	RuleVersion         int                               `json:"rule_version,omitempty"`
	Weeks               []int                             `json:"weeks"`
	FirstCycle          string                            `json:"first_cycle"`
	VUCUnassignedPolicy string                            `json:"vuc_unassigned_policy,omitempty"`
	VUCDay              string                            `json:"vuc_day,omitempty"`
	SecondHalf          bool                              `json:"second_half,omitempty"`
	GroupCalendars      map[string]calendar.GroupCalendar `json:"group_calendars,omitempty"`
	CalendarWeekSubsets bool                              `json:"calendar_week_subsets,omitempty"`
	TwoWeekTemplate     bool                              `json:"two_week_template,omitempty"`
	ExactStudyPeriod    bool                              `json:"exact_study_period,omitempty"`
	CourseTermsEnabled  bool                              `json:"course_terms_enabled,omitempty"`
	CourseTerms         map[int64]CourseTerm              `json:"course_terms,omitempty"`
	Rules               []SlotRule                        `json:"rules,omitempty"`
	Fixed               []FixedLesson                     `json:"fixed,omitempty"`
	RoomEquipment       map[domain.RoomID][]string        `json:"room_equipment,omitempty"`
	RequiredEquipment   map[int64][]string                `json:"required_equipment,omitempty"`
	PartTime            []domain.TeacherID                `json:"part_time,omitempty"`
	Alternating         [][2]int64                        `json:"alternating,omitempty"`
	StandaloneLabs      []int64                           `json:"standalone_labs,omitempty"`
}

// SlotRule allows or excludes slots for the specified participants, room or curriculum item.
type SlotRule struct {
	Room      domain.RoomID `json:"room_id,omitempty"`
	roomIndex int32
	// groupVUCLock marks a dataset-wide reservation, not a configurable policy exception.
	groupVUCLock bool
	Teacher      domain.TeacherID `json:"teacher_id,omitempty"`
	Group        domain.GroupID   `json:"group_id,omitempty"`
	Item         int64            `json:"item_id,omitempty"`
	Days         []string         `json:"days,omitempty"`
	Periods      []uint8          `json:"periods,omitempty"`
	Weeks        []int            `json:"weeks,omitempty"`
	Policy       string           `json:"policy,omitempty"`
	Exception    bool             `json:"exception,omitempty"`
	Allow        bool             `json:"allow"`
}

// FixedLesson pins a lesson to a day, period and room for the listed teaching weeks.
type FixedLesson struct {
	Kind   string          `json:"kind,omitempty"`
	Lesson domain.LessonID `json:"lesson_id"`
	Day    string          `json:"day"`
	Period uint8           `json:"period"`
	Room   domain.RoomID   `json:"room_id"`
	Weeks  []int           `json:"weeks"`
}

// Recurrence identifies a set of exact teaching weeks and its slot parity.
type Recurrence struct {
	Weeks  uint64
	Parity domain.Parity
}

// LessonPlan collects an occurrence's workload, recurrence options and placement restrictions.
type LessonPlan struct {
	ExternalPEOnHold bool
	DatedBlocks      map[[2]uint8]uint64
	OccurrenceID     domain.LessonID
	SeriesID         int64
	EventKind        string
	Duration         uint8
	Hours            int
	Recurrence       []Recurrence
	Partner          domain.LessonID
	Fixed            *Assignment
	LocationKind     domain.LocationKind
	Rules            []SlotRule
	Rooms            []int32
}

// LessonSeries groups stable lesson occurrence IDs under one source curriculum item.
// Recurrence weeks stay on the occurrence assignment so a single week can move independently.
type LessonSeries struct {
	ID            int64
	SemesterHours int
	Occurrences   []domain.LessonID
	Warnings      []string
}

// Semester holds the derived lesson plans, teaching cycles and rules used for exact-week scheduling.
type Semester struct {
	externalPE          map[int32]*externalPEPeriods
	Config              SemesterConfig
	Mask                uint64
	Plans               []LessonPlan
	Series              map[int64]LessonSeries
	Cycles              []uint64
	MoreDays            map[domain.TeacherID]bool
	Warnings            []string
	ReviewRequired      bool
	CourseTerms         []CourseTermSummary
	PlannedSurplusHours int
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

// Policies for VUC workload without an explicit individual day.
const (
	VUCReviewUnassigned          = "review"
	VUCTreatNonFullTimeAsRegular = "non_full_time_regular"
)

func isPhysicalEducation(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "Физическая культура и спорт")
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
func spreadWeeks(weeks []int, count, offset int) Recurrence {
	var r Recurrence
	if count <= 0 || count > len(weeks) {
		return r
	}
	for k := range count {
		index := (k*len(weeks) + offset) / count
		if index >= len(weeks) {
			index = len(weeks) - 1
		}
		r.Weeks |= 1 << (weeks[index] - 1)
	}
	r.Parity = domain.EveryWeek
	return r
}

// BuildSemester validates the semester configuration and derives placement plans from the scheduling problem.
func BuildSemester(p *Problem, cfg SemesterConfig) (*Semester, error) {
	groupVUCDays := hasGroupVUCDays(p)
	if cfg.VUCUnassignedPolicy != "" && cfg.VUCUnassignedPolicy != VUCReviewUnassigned && cfg.VUCUnassignedPolicy != VUCTreatNonFullTimeAsRegular {
		return nil, fmt.Errorf("unsupported VUC unassigned policy %q", cfg.VUCUnassignedPolicy)
	}
	if groupVUCDays {
		// New dataset versions replace the former semester-wide VUC choice.
		cfg.VUCDay = ""
	}
	if cfg.RuleVersion < 0 || cfg.RuleVersion > constraints.Current {
		return nil, fmt.Errorf("unsupported semester rule version %d", cfg.RuleVersion)
	}
	mask, err := weekMask(cfg.Weeks)
	if err != nil || mask == 0 || !slices.IsSorted(cfg.Weeks) || (cfg.FirstCycle != "A" && cfg.FirstCycle != "B") {
		return nil, fmt.Errorf("calendar requires sorted teaching weeks in 1..52 and first_cycle A or B")
	}
	for key, groupCalendar := range cfg.GroupCalendars {
		if key == "" || groupCalendar.Key != key {
			return nil, fmt.Errorf("group calendar key mismatch: %q", key)
		}
		if err := groupCalendar.Validate(); err != nil {
			return nil, fmt.Errorf("group calendar %q: %w", key, err)
		}
	}
	if cfg.VUCDay != "" {
		day, err := domain.ParseDay(cfg.VUCDay)
		if err != nil || uint8(day) >= p.Grid.Days || day != domain.Monday && day != domain.Thursday {
			return nil, fmt.Errorf("VUC day must be Monday or Thursday within the grid")
		}
	}
	s := &Semester{Config: cfg, Mask: mask, Plans: make([]LessonPlan, len(p.Lessons)), Series: make(map[int64]LessonSeries)}
	for i, week := range cfg.Weeks {
		if i%2 == 0 {
			s.Cycles = append(s.Cycles, 0)
		}
		s.Cycles[len(s.Cycles)-1] |= 1 << (week - 1)
	}
	// Minutes or requested meetings alone cannot invent a course calendar.
	templateEnabled := cfg.TwoWeekTemplate && cfg.CalendarWeekSubsets
	byItem := map[int64][]int32{}
	var itemOrder []int64
	for i, l := range p.Lessons {
		if _, ok := byItem[l.Item]; !ok {
			itemOrder = append(itemOrder, l.Item)
		}
		byItem[l.Item] = append(byItem[l.Item], int32(i))
		series := s.Series[l.Item]
		series.ID, series.SemesterHours = l.Item, l.SemesterHours
		series.Occurrences = append(series.Occurrences, l.ID)
		s.Series[l.Item] = series
		s.Plans[i].OccurrenceID, s.Plans[i].SeriesID = l.ID, l.Item
	}
	for item := range cfg.CourseTerms {
		if len(byItem[item]) == 0 {
			return nil, fmt.Errorf("course term refers to an unknown curriculum item %d", item)
		}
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
		if !ok || !hasRoom || dayErr != nil || weekErr != nil || weeks == 0 || weeks&^mask != 0 ||
			s.Plans[idx].Fixed != nil || p.Lessons[idx].DraftReserve {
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
	vucWarned := map[domain.GroupID]bool{}
	for _, item := range itemOrder {
		list := byItem[item]
		var reserve []int32
		list = slices.DeleteFunc(slices.Clone(list), func(i int32) bool {
			if p.Lessons[i].DraftReserve {
				reserve = append(reserve, i)
				return true
			}
			return false
		})
		if len(list) == 0 {
			return nil, fmt.Errorf("curriculum item %d has draft reserves but no base occurrence", item)
		}
		first := &p.Lessons[list[0]]
		vuc := domain.IsVUCDiscipline(p.Disciplines[first.Discipline].Name)
		if cfg.VUCUnassignedPolicy == "" { // Keep the historical saved occurrence definition.
			vuc = strings.EqualFold(strings.TrimSpace(p.Disciplines[first.Discipline].Name), "Основы военной подготовки")
		}
		externalVUC := vuc && groupVUCDays
		ordinaryNonFullTime := false
		if vuc && cfg.VUCUnassignedPolicy != "" {
			// Only whole, unambiguous audiences can be projected outside the solver.
			// A declared day must not cause a shared curriculum item to disappear.
			allGroups := map[domain.GroupID]Group{}
			var groups []Group
			for _, index := range list {
				for _, unit := range p.Lessons[index].Units {
					g := p.Groups[p.Units[unit].Group]
					if _, seen := allGroups[g.ID]; !seen {
						allGroups[g.ID] = g
						groups = append(groups, g)
					}
				}
			}
			explicit := 0
			day := ""
			conflict, mixedForms := false, false
			ordinaryNonFullTime = len(groups) > 0
			for _, g := range groups {
				mixedForms = mixedForms || g.StudyForm != groups[0].StudyForm
				ordinaryNonFullTime = ordinaryNonFullTime && (g.StudyForm == "part_time" || g.StudyForm == "correspondence")
				if g.VUCDay != "" {
					explicit++
					conflict = conflict || day != "" && g.VUCDay != day
					day = g.VUCDay
				}
			}
			ordinaryNonFullTime = ordinaryNonFullTime && explicit == 0 && !mixedForms
			externalVUC = len(groups) > 0 && explicit == len(groups) && !conflict
			if !externalVUC {
				for _, g := range groups {
					needsReview := conflict || mixedForms || explicit > 0 || !ordinaryNonFullTime || cfg.VUCUnassignedPolicy != VUCTreatNonFullTimeAsRegular
					if needsReview && !vucWarned[g.ID] {
						s.ReviewRequired = true
						vucWarned[g.ID] = true
						switch {
						case conflict || mixedForms || explicit > 0:
							s.Warnings = append(s.Warnings, fmt.Sprintf("Группа %s: неоднозначный поток по ВУЦ; нагрузка сохранена, требуется сверка.", g.Name))
						case ordinaryNonFullTime:
							s.Warnings = append(s.Warnings, fmt.Sprintf("Группа %s: нет индивидуального дня ВУЦ; обычное размещение в черновике требует подтверждения.", g.Name))
						default:
							s.Warnings = append(s.Warnings, fmt.Sprintf("Группа %s: не указан индивидуальный день ВУЦ; требуется ручная сверка.", g.Name))
						}
					}
				}
			}
		}
		if externalVUC {
			if _, explicit := cfg.CourseTerms[item]; explicit {
				return nil, fmt.Errorf("course term cannot modify external VUC item %d", item)
			}
			for _, unit := range first.Units {
				group := p.Groups[p.Units[unit].Group]
				if group.VUCDay == "" {
					s.ReviewRequired = true
					s.Warnings = append(s.Warnings, fmt.Sprintf("VUC day missing for group %d in curriculum item %d", group.ID, item))
				}
			}
			for _, index := range list {
				s.Plans[index].Duration = 0
				s.Plans[index].EventKind = "external_vuc"
			}
			continue
		}
		if first.SemesterHours <= 0 {
			return nil, fmt.Errorf("curriculum item %d has no exact semester hours", item)
		}
		itemWeeks := cfg.Weeks
		if cfg.CalendarWeekSubsets {
			itemWeeks = commonTeachingWeeks(p, cfg, *first)
		}
		if len(itemWeeks) == 0 {
			return nil, fmt.Errorf("curriculum item %d has no common teaching weeks", item)
		}
		lab := first.Kind == "lab"
		discipline := p.Disciplines[first.Discipline].Name
		editable := CourseTermEditable(first.Kind, discipline, first.SemesterHours) &&
			!slices.ContainsFunc(list, func(i int32) bool { return s.Plans[i].Fixed != nil })
		ordinary := editable && !lab
		requestedHours := first.SemesterHours
		var course *CourseTermSummary
		if term, explicit := cfg.CourseTerms[item]; explicit ||
			cfg.CourseTermsEnabled && ordinary && appliesCourseHypothesis(p, cfg, *first) {
			if !editable || lab && term.DraftSurplusHours != 0 {
				return nil, fmt.Errorf("course term or surplus is not supported for curriculum item %d", item)
			}
			blockHours := 2
			if lab {
				blockHours = 4
			}
			var reserveUsed int
			var err error
			itemWeeks, course, reserveUsed, err = s.courseWindow(item, itemWeeks, term, explicit, first.SemesterHours, blockHours, len(list), len(reserve))
			if err != nil {
				return nil, err
			}
			requestedHours = course.PlannedHours
			list = append(list, reserve[:reserveUsed]...)
		}
		var template [][]Recurrence
		if templateEnabled && ordinary && hasConfirmedTemplateCalendars(p, cfg, *first) {
			template = s.twoWeekSeries(itemWeeks, requestedHours/2, first.SemesterHours/2, len(list))
		}
		residualPair := lab && first.SemesterHours%4 == 2 && first.SemesterHours > 2
		if lab && first.SemesterHours <= 72 && !residualPair {
			slices.SortFunc(list, func(a, b int32) int { return p.Lessons[a].Sequence - p.Lessons[b].Sequence })
			keep := 1
			if (cfg.CalendarWeekSubsets || course != nil) && first.SemesterHours%4 == 0 {
				keep = (requestedHours + 4*len(itemWeeks) - 1) / (4 * len(itemWeeks))
				if keep > len(list) {
					return nil, fmt.Errorf("curriculum item %d needs more occurrence records for its teaching weeks", item)
				}
			}
			for _, l := range list[keep:] {
				if s.Plans[l].Fixed != nil {
					return nil, fmt.Errorf("fixed event refers to an unused legacy projection of item %d", item)
				}
			}
			list = list[:keep]
		}
		residual := residualPair
		if lab && first.SemesterHours%2 != 0 {
			return nil, fmt.Errorf("curriculum item %d has an odd number of academic hours", item)
		}
		doubleBlocks := 0
		if residual {
			doubleBlocks = first.SemesterHours / 4
		}
		requiredOccurrences := doubleBlocks
		if residual {
			requiredOccurrences++
		}
		if requiredOccurrences == 0 {
			requiredOccurrences = 1
		}
		if requiredOccurrences > len(list) {
			return nil, fmt.Errorf("curriculum item %d needs %d occurrence records for its double blocks and residual pair; found %d", item, requiredOccurrences, len(list))
		}
		if !cfg.CalendarWeekSubsets && doubleBlocks > len(cfg.Weeks) {
			return nil, fmt.Errorf("curriculum item %d needs more blocks than the calendar has", item)
		}
		var scheduled int
		for position, i := range list {
			plan := &s.Plans[i]
			l := p.Lessons[i]
			duration, blocks := 1, 0
			if residual {
				switch {
				case position < doubleBlocks:
					duration, blocks = 2, 1
				case residual && position == doubleBlocks:
					blocks = 1
				}
			} else {
				duration = 1
				if lab && first.SemesterHours%4 == 0 {
					duration = 2
				}
				plan.Duration = uint8(duration)
				sessions := requestedHours / (2 * duration)
				blocks = sessions / len(list)
				if position < sessions%len(list) {
					blocks++
				}
				if template != nil {
					blocks = 0
					if variants := template[position]; len(variants) != 0 {
						blocks = bits.OnesCount64(variants[0].Weeks)
					}
				}
			}
			plan.Duration = uint8(duration)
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
				switch {
				case template != nil:
					plan.Recurrence = template[position]
				case cfg.CalendarWeekSubsets && lab && first.SemesterHours == 16:
					var phaseWeeks [2][]int
					for _, week := range itemWeeks {
						phase := slices.Index(cfg.Weeks, week) % 2
						if cfg.FirstCycle == "B" {
							phase = 1 - phase
						}
						phaseWeeks[phase] = append(phaseWeeks[phase], week)
					}
					switch {
					case len(phaseWeeks[0]) >= blocks && len(phaseWeeks[1]) >= blocks:
						for phase, parity := range []domain.Parity{domain.OddWeek, domain.EvenWeek} {
							recurrence := spreadWeeks(phaseWeeks[phase], blocks, 0)
							recurrence.Parity = parity
							plan.Recurrence = append(plan.Recurrence, recurrence)
						}
					case blocks <= len(itemWeeks):
						plan.Recurrence = []Recurrence{spreadWeeks(itemWeeks, blocks, 0)}
					default:
						return nil, fmt.Errorf("curriculum item %d needs more occurrence records for its teaching weeks", item)
					}
				case lab && first.SemesterHours == 16 && len(itemWeeks) >= 16 && slices.Equal(itemWeeks, cfg.Weeks):
					for phase, parity := range []domain.Parity{domain.OddWeek, domain.EvenWeek} {
						var r Recurrence
						for k := range blocks {
							r.Weeks |= 1 << (cfg.Weeks[phase*2+k*4] - 1)
						}
						r.Parity = parity
						plan.Recurrence = append(plan.Recurrence, r)
					}
				default:
					if blocks > len(itemWeeks) {
						return nil, fmt.Errorf("curriculum item %d needs more occurrence records for its teaching weeks", item)
					}
					plan.Recurrence = []Recurrence{spreadWeeks(itemWeeks, blocks, position)}
				}
			}
			if slices.ContainsFunc(l.Teachers, func(t int32) bool { return len(p.Teachers[t].DatedBlocks) > 0 }) {
				for _, unit := range l.Units {
					group := p.Groups[p.Units[unit].Group]
					if _, ok := cfg.GroupCalendars[group.CalendarKey]; !ok {
						return nil, fmt.Errorf("dated teacher availability needs an explicit calendar for group %d", group.ID)
					}
				}
				plan.DatedBlocks = datedBlocks(p, cfg, l)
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
			if groupVUCDays {
				plan.Rules = append(plan.Rules, groupVUCDayRules(p, cfg, l)...)
			}
			if cfg.VUCDay != "" && vuc && !ordinaryNonFullTime &&
				!slices.ContainsFunc(plan.Rules, func(rule SlotRule) bool {
					return rule.Item == l.Item && rule.Allow && slices.Contains(rule.Days, cfg.VUCDay)
				}) {
				plan.Rules = append(plan.Rules, SlotRule{Item: l.Item, Days: []string{cfg.VUCDay}, Allow: true})
			}
			for _, r := range l.Rooms {
				if p.Rooms[r].Capacity >= l.Size && equipmentFits(cfg, &p.Rooms[r], item) {
					plan.Rooms = append(plan.Rooms, r)
				}
			}
		}
		if scheduled != requestedHours {
			return nil, fmt.Errorf("calendar schedules %d of %d academic hours for curriculum item %d", scheduled, requestedHours, item)
		}
		if course != nil {
			s.CourseTerms = append(s.CourseTerms, *course)
			s.PlannedSurplusHours += max(0, scheduled-first.SemesterHours)
		}
		if residual {
			series := s.Series[item]
			series.Warnings = append(series.Warnings, "2 academic hours remain as a single final pair after double laboratory blocks")
			s.Series[item] = series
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
			if cfg.CalendarWeekSubsets {
				s.ReviewRequired = true
				s.Warnings = append(s.Warnings, "Ambiguous alternating lab subgroup mapping requires review")
				continue
			}
			ids := make([]int64, 0, len(one)+len(two))
			for _, l := range slices.Concat(one, two) {
				ids = append(ids, p.Lessons[l].Item)
			}
			return nil, fmt.Errorf("ambiguous alternating labs, review curriculum items %v", ids)
		}
		if len(one) == 1 && len(two) == 1 {
			if cfg.CalendarWeekSubsets && (!slices.ContainsFunc(s.Plans[one[0]].Recurrence, func(r Recurrence) bool { return r.Parity == domain.OddWeek }) || !slices.ContainsFunc(s.Plans[two[0]].Recurrence, func(r Recurrence) bool { return r.Parity == domain.EvenWeek })) {
				s.ReviewRequired = true
				s.Warnings = append(s.Warnings, "Alternating labs need confirmed compatible weeks")
				continue
			}
			if err := link(one[0], two[0]); err != nil {
				return nil, err
			}
		}
	}
	if len(confirmed) != len(manual) {
		return nil, fmt.Errorf("manual alternating pair does not match eligible subgroups")
	}
	if err := applySpecialCoursePlans(p, s); err != nil {
		return nil, err
	}
	if cfg.CalendarWeekSubsets && len(cfg.GroupCalendars) != 0 {
		addCalendarRecurrences(p, s)
	}
	if err := s.buildExternalPE(p); err != nil {
		return nil, err
	}
	return s, nil
}

func hasGroupVUCDays(p *Problem) bool {
	return p != nil && slices.ContainsFunc(p.Groups, func(group Group) bool { return group.VUCDay != "" })
}

func groupVUCDayRules(p *Problem, cfg SemesterConfig, lesson Lesson) []SlotRule {
	rules := make([]SlotRule, 0, len(lesson.Units))
	seen := make(map[domain.GroupID]bool, len(lesson.Units))
	for _, unit := range lesson.Units {
		group := p.Groups[p.Units[unit].Group]
		if group.VUCDay == "" || seen[group.ID] {
			continue
		}
		seen[group.ID] = true
		weeks := cfg.Weeks
		if calendar, ok := cfg.GroupCalendars[group.CalendarKey]; ok {
			weeks = calendar.Weeks
		}
		rules = append(rules, SlotRule{Group: group.ID, Days: []string{group.VUCDay}, Weeks: slices.Clone(weeks), Policy: "group-vuc-day", groupVUCLock: true})
	}
	return rules
}

func isTargetStudyGroup(g Group, course int) bool {
	return g.Course == course && g.StudyForm == "full_time" &&
		(g.EducationLevel == "bachelor" || g.EducationLevel == "specialist")
}

func applySpecialCoursePlans(p *Problem, s *Semester) error {
	var peGroups, scheduledPE map[int32]bool
	onlinePEItems := map[int64]bool{}
	peGroups, scheduledPE = map[int32]bool{}, map[int32]bool{}
	for gi, group := range p.Groups {
		if s.Config.SecondHalf && isTargetStudyGroup(group, 3) {
			peGroups[int32(gi)] = true
		}
	}
	for li := range p.Lessons {
		lesson := &p.Lessons[li]
		plan := &s.Plans[li]
		groups := make([]int32, 0, len(lesson.Units))
		for _, unit := range lesson.Units {
			group := p.Units[unit].Group
			if !slices.Contains(groups, group) {
				groups = append(groups, group)
			}
		}
		if s.Config.SecondHalf && isPhysicalEducation(p.Disciplines[lesson.Discipline].Name) {
			allTarget := len(groups) > 0 && !slices.ContainsFunc(groups, func(g int32) bool { return !peGroups[g] })
			if allTarget {
				if p.Grid.Days <= uint8(domain.Saturday) || p.Grid.PeriodsPerDay < 7 {
					return fmt.Errorf("spring online PE requires Saturday period 7 in the time grid")
				}
				plan.EventKind, plan.LocationKind = "pe_online", domain.Online
				plan.Rooms = nil
				plan.Rules = append(plan.Rules, SlotRule{Item: lesson.Item, Days: []string{"SA"}, Periods: []uint8{7}, Allow: true})
				onlinePEItems[lesson.Item] = true
				for _, group := range groups {
					scheduledPE[group] = true
				}
			}
		}
		if lesson.Kind == "curator" && slices.ContainsFunc(groups, func(group int32) bool { return isTargetStudyGroup(p.Groups[group], 1) }) {
			if p.Grid.PeriodsPerDay < 5 {
				return fmt.Errorf("curator hour requires Monday period 5 in the time grid")
			}
			plan.EventKind = "curator"
			plan.Rules = append(plan.Rules, SlotRule{Item: lesson.Item, Days: []string{"MO"}, Periods: []uint8{5}, Allow: true})
		}
	}
	for item := range onlinePEItems {
		weeks := 0
		for i, lesson := range p.Lessons {
			if lesson.Item != item || s.Plans[i].EventKind != "pe_online" {
				continue
			}
			for _, recurrence := range s.Plans[i].Recurrence {
				weeks += bits.OnesCount64(recurrence.Weeks)
			}
		}
		if weeks != len(s.Config.Weeks) {
			warning := fmt.Sprintf("spring online PE for item %d covers %d of %d teaching weeks; review semester hours", item, weeks, len(s.Config.Weeks))
			series := s.Series[item]
			series.Warnings = append(series.Warnings, warning)
			s.Series[item] = series
			s.Warnings = append(s.Warnings, warning)
			s.ReviewRequired = true
		}
	}
	if s.Config.SecondHalf {
		for group := range peGroups {
			if scheduledPE[group] {
				continue
			}
			warning := fmt.Sprintf("group %s has no spring online PE curriculum row", p.Groups[group].Name)
			s.Warnings = append(s.Warnings, warning)
			s.ReviewRequired = true
		}
	}
	slices.Sort(s.Warnings)
	return nil
}

// Calendar validation has already run for every explicit calendar in the
// configuration. Require certainty for the audiences of this specific item;
// a later study form with a missing calendar must not re-shape a saved item's plan.
func hasConfirmedTemplateCalendars(p *Problem, cfg SemesterConfig, lesson Lesson) bool {
	if len(lesson.Units) == 0 {
		return false
	}
	for _, unit := range lesson.Units {
		group := p.Groups[p.Units[unit].Group]
		cal, ok := cfg.GroupCalendars[group.CalendarKey]
		if !ok || !cal.Confirmed || (len(cal.Weeks) != 12 && len(cal.Weeks) != 16) {
			return false
		}
	}
	return true
}

// twoWeekSeries seeds active occurrence records from the A/B template. A
// 24-meeting series gets a weekly primary occurrence and a residual occurrence.
// For 8/12 meetings, seed one slot per cycle where possible, then supplement
// the opposite week. A recurrence choice must not create excess curriculum hours.
func (s *Semester) twoWeekSeries(weeks []int, sessions, curriculumSessions, occurrences int) [][]Recurrence {
	if (curriculumSessions != 8 && curriculumSessions != 12 && curriculumSessions != 24) ||
		len(weeks) == 0 || sessions > len(weeks)*occurrences {
		return nil
	}
	out := make([][]Recurrence, occurrences)
	teaching, _ := weekMask(weeks)
	for index := 0; sessions > 0; index++ {
		count := min(sessions, len(weeks))
		sessions -= count
		if count == len(weeks) {
			out[index] = []Recurrence{{Weeks: teaching, Parity: domain.EveryWeek}}
			continue
		}
		for phase := range 2 {
			preferred := s.pattern(phase, 2)
			var primary, secondary []int
			for _, cycle := range s.Cycles {
				common := teaching & cycle
				if common == 0 {
					continue
				}
				first := common & preferred.Weeks
				if first == 0 {
					first = common
				}
				chosen := first & -first
				primary = append(primary, bits.TrailingZeros64(chosen)+1)
				if second := common &^ chosen; second != 0 {
					secondary = append(secondary, bits.TrailingZeros64(second)+1)
				}
			}
			r := spreadWeeks(primary, min(count, len(primary)), 0)
			if count > len(primary) {
				r.Weeks |= spreadWeeks(secondary, count-len(primary), 0).Weeks
			}
			if r.Weeks&^preferred.Weeks == 0 {
				r.Parity = preferred.Parity
			}
			if !slices.Contains(out[index], r) {
				out[index] = append(out[index], r)
			}
		}
	}
	return out
}

// audienceHasTeachingDay checks the intersection for a stream. An unknown
// calendar leaves a draft schedulable, but still prevents approval.
func audienceHasTeachingDay(p *Problem, cfg SemesterConfig, lesson Lesson, week, day int) bool {
	return !slices.ContainsFunc(lesson.Units, func(unit int32) bool {
		group := p.Groups[p.Units[unit].Group]
		cal, ok := cfg.GroupCalendars[group.CalendarKey]
		return ok && !cal.HasTeachingDay(week, day)
	})
}

// commonTeachingWeeks uses only weeks with at least one teaching day shared by
// every group in the stream. Individual day exceptions are checked on placement.
func commonTeachingWeeks(p *Problem, cfg SemesterConfig, lesson Lesson) []int {
	available := make([]int, 0, len(cfg.Weeks))
	for _, week := range cfg.Weeks {
		for day := 0; day < int(p.Grid.Days); day++ {
			if audienceHasTeachingDay(p, cfg, lesson, week, day) {
				available = append(available, week)
				break
			}
		}
	}
	return available
}

// addCalendarRecurrences makes a bounded fallback when the planned weeks
// intersect an excluded actual date. Keep the unaffected weeks and prefer the
// nearest available replacement in the same parity for parity-bound lessons.
// The original plan remains valid for other weekdays and for saved snapshots.
func addCalendarRecurrences(p *Problem, s *Semester) {
	phaseMasks := map[domain.Parity]uint64{
		domain.EveryWeek: s.Mask,
	}
	for phase := range 2 {
		r := s.pattern(phase, 2)
		phaseMasks[r.Parity] = r.Weeks
	}
	days := min(int(p.Grid.Days), int(domain.Saturday)+1)
	groupDayMasks := make(map[string][7]uint64, len(s.Config.GroupCalendars))
	for key, cal := range s.Config.GroupCalendars {
		var masks [7]uint64
		for day := range days {
			for _, week := range s.Config.Weeks {
				if cal.HasTeachingDay(week, day) {
					masks[day] |= 1 << (week - 1)
				}
			}
		}
		groupDayMasks[key] = masks
	}
	for i, lesson := range p.Lessons {
		plan := &s.Plans[i]
		if plan.Duration == 0 || plan.Fixed != nil || len(plan.Recurrence) == 0 {
			continue
		}
		original := plan.Recurrence
		for day := range days {
			available := s.Mask
			for _, unit := range lesson.Units {
				if masks, ok := groupDayMasks[p.Groups[p.Units[unit].Group].CalendarKey]; ok {
					available &= masks[day]
				}
			}
			for _, r := range original {
				missing := r.Weeks &^ available
				if missing == 0 {
					continue
				}
				choices := available & phaseMasks[r.Parity] &^ r.Weeks
				if bits.OnesCount64(choices) < bits.OnesCount64(missing) {
					continue
				}
				alternative := Recurrence{Weeks: r.Weeks & available, Parity: r.Parity}
				for missing != 0 {
					week := bits.TrailingZeros64(missing)
					missing &^= 1 << week
					nearest, distance := 0, 53
					for options := choices; options != 0; {
						candidate := bits.TrailingZeros64(options)
						options &^= 1 << candidate
						if d := max(week-candidate, candidate-week); d < distance {
							nearest, distance = candidate, d
						}
					}
					alternative.Weeks |= 1 << nearest
					choices &^= 1 << nearest
				}
				if !slices.Contains(plan.Recurrence, alternative) {
					plan.Recurrence = append(plan.Recurrence, alternative)
				}
			}
		}
	}
}

// calendarsShareWeekAxis verifies that one mask bit always denotes the same
// actual Monday and A/B phase, even when calendars are subsets.
func (s *Semester) calendarsShareWeekAxis(p *Problem) bool {
	datesByWeek := make(map[int]string)
	weeksByDate := make(map[string]int)
	for _, group := range p.Groups {
		c, ok := s.Config.GroupCalendars[group.CalendarKey]
		if !ok || !c.CanApprove() {
			return false
		}
		for _, week := range c.Weeks {
			index := slices.Index(s.Config.Weeks, week)
			if index < 0 {
				return false
			}
			date := c.WeekStarts[week]
			if existing, ok := datesByWeek[week]; ok && existing != date {
				return false
			}
			if existing, ok := weeksByDate[date]; ok && existing != week {
				return false
			}
			datesByWeek[week], weeksByDate[date] = date, week
			phase := s.Config.FirstCycle
			if index%2 == 1 {
				if phase == "A" {
					phase = "B"
				} else {
					phase = "A"
				}
			}
			actual, err := c.Cycle(week)
			if err != nil || actual != phase {
				return false
			}
		}
	}
	previous := ""
	for _, week := range s.Config.Weeks {
		date, ok := datesByWeek[week]
		if !ok {
			continue
		}
		if previous != "" && date <= previous {
			return false
		}
		previous = date
	}
	return true
}

// CalendarsConfirmed reports whether every group has an approved explicit
// calendar. Legacy semester configurations without group calendars remain drafts.
func (s *Semester) CalendarsConfirmed(p *Problem) bool {
	if s == nil || len(s.Config.GroupCalendars) == 0 {
		return false
	}
	if s.Config.CalendarWeekSubsets {
		return s.calendarsShareWeekAxis(p)
	}
	var reference calendar.GroupCalendar
	var referenceDates []string
	for _, group := range p.Groups {
		c, ok := s.Config.GroupCalendars[group.CalendarKey]
		if !ok || !c.CanApprove() || !slices.Equal(c.Weeks, s.Config.Weeks) || c.FirstCycle != s.Config.FirstCycle || len(c.ExcludedDates) != 0 {
			return false
		}
		dates, err := c.AvailableDates()
		if err != nil {
			return false
		}
		if reference.Key == "" {
			reference = c
			referenceDates = dates
		} else if !slices.Equal(dates, referenceDates) || !slices.EqualFunc(c.Weeks, reference.Weeks, func(a, b int) bool { return a == b && c.WeekStarts[a] == reference.WeekStarts[b] }) {
			return false
		}
	}
	return true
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
	if l.ExternalPEOnHold {
		return false
	}
	if a.Slot.Day > domain.Saturday && l.Fixed == nil {
		return false
	}
	for period := int(a.Slot.Period); period < int(a.Slot.Period)+a.Length(); period++ {
		if l.DatedBlocks[[2]uint8{uint8(a.Slot.Day), uint8(period)}]&a.Weeks != 0 {
			return false
		}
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
			if r.groupVUCLock {
				return false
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

// datedBlocks translates absolute dates using each audience group's confirmed
// week starts, so a council block never spills over to another week.
func datedBlocks(p *Problem, cfg SemesterConfig, lesson Lesson) map[[2]uint8]uint64 {
	var result map[[2]uint8]uint64
	for _, teacher := range lesson.Teachers {
		for _, block := range p.Teachers[teacher].DatedBlocks {
			date, err := time.Parse(time.DateOnly, block.Date)
			if err != nil {
				continue
			}
			day := (int(date.Weekday()) + 6) % 7
			monday := date.AddDate(0, 0, -day).Format(time.DateOnly)
			for _, unit := range lesson.Units {
				cal := cfg.GroupCalendars[p.Groups[p.Units[unit].Group].CalendarKey]
				for _, week := range cfg.Weeks {
					if cal.WeekStarts[week] != monday {
						continue
					}
					if result == nil {
						result = make(map[[2]uint8]uint64)
					}
					result[[2]uint8{uint8(day), block.Period}] |= 1 << (week - 1)
				}
			}
		}
	}
	return result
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

// Assignment combines a chosen slot, room and recurrence with the lesson's duration and alternating partner.
func (l LessonPlan) Assignment(slot domain.Slot, room int32, r Recurrence) Assignment {
	slot.Parity = r.Parity
	return Assignment{Placed: true, Slot: slot, Room: room, Weeks: r.Weeks, Duration: l.Duration, AlternatingWith: l.Partner}
}

// SemesterSnapshot preserves the rule inputs and the four-day feasibility decisions.
type SemesterSnapshot struct {
	PlannedSurplusHours int                        `json:"planned_surplus_hours,omitempty"`
	MissingReasons      map[domain.LessonID]string `json:"missing_reasons,omitempty"`
	Config              SemesterConfig             `json:"config"`
	MoreDays            map[domain.TeacherID]bool  `json:"more_days,omitempty"`
}
