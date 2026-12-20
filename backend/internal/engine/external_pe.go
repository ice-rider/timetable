package engine

import (
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

// PeriodTime comes from the active bell grid, not the source row's label.
type PeriodTime struct {
	Period      int `json:"period"`
	StartMinute int `json:"start_minute"`
	EndMinute   int `json:"end_minute"`
}

// ExternalPEInput is an immutable off-grid attendance/resource reservation,
// never an ordinary lesson, workload entry, or room booking.
type ExternalPEInput struct {
	SourceID       string             `json:"source_id"`
	Sheet          string             `json:"sheet,omitempty"`
	SourceRow      int                `json:"source_row,omitempty"`
	DeclaredPeriod int                `json:"declared_period,omitempty"`
	Date           string             `json:"date,omitempty"`
	Day            domain.Day         `json:"day"`
	Weeks          uint64             `json:"weeks,omitempty"` // zero: provisional regular weekly reservation
	StartMinute    int                `json:"start_minute"`
	EndMinute      int                `json:"end_minute"`
	Audience       domain.Audience    `json:"audience"`
	Teachers       []domain.TeacherID `json:"teachers,omitempty"` // explicitly confirmed only
}

func cloneExternalPE(events []ExternalPEInput) []ExternalPEInput {
	out := slices.Clone(events)
	for i := range out {
		out[i].Audience = slices.Clone(out[i].Audience)
		out[i].Teachers = slices.Clone(out[i].Teachers)
	}
	return out
}

// FreezeExternalPE copies current source reservations into newly generated
// exact-week snapshots. Reopening old snapshots never calls this function.
func FreezeExternalPE(cfg *SemesterConfig, p *Problem) {
	if len(p.ExternalPE) > 0 {
		cfg.ExternalPE = cloneExternalPE(p.ExternalPE)
		cfg.PeriodTimes = slices.Clone(p.PeriodTimes)
	}
}

func validExternalPE(e ExternalPEInput) bool {
	if strings.TrimSpace(e.SourceID) == "" || e.Day > domain.Sunday || e.Weeks&^AllWeeks != 0 ||
		e.StartMinute < 0 || e.EndMinute > 24*60 || e.StartMinute >= e.EndMinute || len(e.Audience) == 0 {
		return false
	}
	if e.Date != "" {
		d, err := time.Parse(time.DateOnly, e.Date)
		return err == nil && domain.Day((int(d.Weekday())+6)%7) == e.Day && bits.OnesCount64(e.Weeks) == 1
	}
	return true
}

func (b *problemBuilder) addExternalPE(in Input) error {
	seen := map[string]bool{}
	for _, e := range in.ExternalPE {
		if !validExternalPE(e) || seen[e.SourceID] {
			return invalid("invalid or duplicate external PE event")
		}
		seen[e.SourceID] = true
		for _, m := range e.Audience {
			if _, known := b.groups[m.Group]; !known {
				return invalid("external PE has an unknown group")
			}
			if m.IsWhole() {
				if m.Part != 0 {
					return invalid("external PE has an invalid whole group")
				}
				continue
			}
			if m.Part == 0 {
				return invalid("external PE has an invalid subgroup")
			}
			if _, known := b.subSizes[m]; !known {
				if _, used := b.units[m]; !used {
					return invalid("external PE has an unknown subgroup")
				}
			}
		}
		for _, teacher := range e.Teachers {
			if _, known := b.teachers[teacher]; !known {
				return invalid("external PE has an unknown confirmed teacher")
			}
		}
	}
	b.p.ExternalPE = cloneExternalPE(in.ExternalPE)
	b.p.PeriodTimes = slices.Clone(in.PeriodTimes)
	return nil
}

type externalPEPeriods [7][16]uint64

func (s *Semester) buildExternalPE(p *Problem) error {
	if len(s.Config.ExternalPE) == 0 {
		return nil
	}
	count := int(p.Grid.PeriodsPerDay)
	if count > 16 || len(s.Config.PeriodTimes) != count {
		return fmt.Errorf("external PE requires the exact start and end of every period")
	}
	periods := make([]PeriodTime, count)
	for _, v := range s.Config.PeriodTimes {
		if v.Period < 1 || v.Period > count || v.StartMinute < 0 || v.EndMinute > 24*60 || v.StartMinute >= v.EndMinute || periods[v.Period-1].Period != 0 {
			return fmt.Errorf("external PE requires a valid exact period grid")
		}
		periods[v.Period-1] = v
	}
	for i := 1; i < count; i++ {
		if periods[i].StartMinute < periods[i-1].EndMinute {
			return fmt.Errorf("external PE period grid contains overlapping periods")
		}
	}
	groups := map[domain.GroupID]Group{}
	for _, g := range p.Groups {
		groups[g.ID] = g
	}
	events := cloneExternalPE(s.Config.ExternalPE)
	s.Config.ExternalPE = events
	s.Config.PeriodTimes = slices.Clone(s.Config.PeriodTimes)
	s.externalPE = map[int32]*externalPEPeriods{}
	seen := map[string]bool{}
	for _, event := range events {
		if !validExternalPE(event) || seen[event.SourceID] {
			return fmt.Errorf("invalid external PE event in exact-week snapshot")
		}
		seen[event.SourceID] = true
		weeks := event.Weeks & s.Mask
		if event.Weeks == 0 {
			weeks = s.Mask
			s.ReviewRequired = true
		}
		available := func(m domain.Member) uint64 {
			g, found := groups[m.Group]
			if !found {
				return weeks
			} // omitted cohort's confirmed teacher is still busy
			cal, ok := s.Config.GroupCalendars[g.CalendarKey]
			if !ok || event.Weeks != 0 {
				return weeks
			}
			var mask uint64
			for w := weeks; w > 0; w &= w - 1 {
				week := bits.TrailingZeros64(w) + 1
				if cal.HasTeachingDay(week, int(event.Day)) {
					mask |= 1 << (week - 1)
				}
			}
			return mask
		}
		var teacherWeeks uint64
		eventGroups := make(map[domain.Member]uint64, len(event.Audience))
		for _, m := range event.Audience {
			if event.Date != "" {
				group, known := groups[m.Group]
				cal, confirmed := s.Config.GroupCalendars[group.CalendarKey]
				if known && confirmed && cal.CanApprove() {
					week := bits.TrailingZeros64(event.Weeks) + 1
					monday, err := time.Parse(time.DateOnly, cal.WeekStarts[week])
					if err != nil || monday.AddDate(0, 0, int(event.Day)).Format(time.DateOnly) != event.Date {
						return fmt.Errorf("external PE date differs from confirmed teaching week")
					}
				} else if known {
					s.ReviewRequired = true
				}
			}
			w := available(m)
			eventGroups[m] = w
			teacherWeeks |= w
		}
		var overlapping []int
		for i, v := range periods {
			if v.StartMinute < event.EndMinute && event.StartMinute < v.EndMinute {
				overlapping = append(overlapping, i)
			}
		}
		for i, l := range p.Lessons {
			var block uint64
			if slices.ContainsFunc(l.Teachers, func(t int32) bool { return slices.Contains(event.Teachers, p.Teachers[t].ID) }) {
				block |= teacherWeeks
			}
			var audienceBlock uint64
			for _, ui := range l.Units {
				u := p.Units[ui]
				m := domain.WholeGroup(p.Groups[u.Group].ID)
				if u.Division != None {
					m = domain.Subgroup(m.Group, p.DivisionName(u.Division), u.Part)
				}
				for _, ref := range event.Audience {
					if m.Overlaps(ref) {
						audienceBlock |= eventGroups[ref]
					}
				}
			}
			if audienceBlock != 0 && s.Plans[i].Duration > 0 && isExternalPEDiscipline(p.Disciplines[l.Discipline].Name) {
				s.Plans[i].ExternalPEOnHold = true
			}
			block |= audienceBlock
			if block == 0 || len(overlapping) == 0 {
				continue
			}
			cells := s.externalPE[int32(i)]
			if cells == nil {
				cells = new(externalPEPeriods)
				s.externalPE[int32(i)] = cells
			}
			for _, period := range overlapping {
				cells[event.Day][period] |= block
			}
		}
	}
	held := 0
	for _, plan := range s.Plans {
		if plan.ExternalPEOnHold && plan.Partner != 0 {
			if partner, ok := p.LessonIndex(plan.Partner); ok {
				s.Plans[partner].ExternalPEOnHold = true
			}
		}
	}
	for _, plan := range s.Plans {
		if !plan.ExternalPEOnHold {
			continue
		}
		if plan.Fixed != nil {
			return fmt.Errorf("external PE conflicts with a fixed curriculum PE occurrence; reconcile before generation")
		}
		held++
	}
	if held > 0 {
		s.ReviewRequired = true
		s.Warnings = append(s.Warnings, fmt.Sprintf("ОФП: %d блоков оставлены на сверку, чтобы не создать повторное занятие. Часы не засчитаны.", held))
	}
	return nil
}

// BlocksExternalPE tests the candidate's specific attendance weeks and real
// bell intervals. The index is immutable and parallel solver workers share it.
func (s *Semester) BlocksExternalPE(lesson int32, a Assignment) bool {
	if s == nil || !a.Placed || a.Slot.Period == 0 || a.Slot.Day > domain.Sunday {
		return false
	}
	ix := s.externalPE[lesson]
	if ix == nil {
		return false
	}
	for off := range a.Length() {
		period := int(a.Slot.Period) - 1 + off
		if period < 16 && ix[a.Slot.Day][period]&a.Weeks != 0 {
			return true
		}
	}
	return false
}

func isExternalPEDiscipline(name string) bool {
	normalized := strings.Join(strings.Fields(strings.ToLower(name)), " ")
	return normalized == "офп" || normalized == "общая физическая подготовка"
}
