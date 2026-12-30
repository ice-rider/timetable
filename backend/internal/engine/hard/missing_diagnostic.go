package hard

import (
	"math/bits"
	"sort"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// MissingDiagnostic reconciles uncovered academic hours for a semester layer.
type MissingDiagnostic struct {
	TotalHours int                      `json:"total_hours"`
	Layer      engine.StudyFormLayer    `json:"layer,omitempty"`
	Items      []MissingDiagnosticItem  `json:"items"`
	ByReason   []MissingDiagnosticTotal `json:"by_reason"`
}

// MissingDiagnosticTotal aggregates uncovered hours for a diagnostic reason.
type MissingDiagnosticTotal struct {
	ReasonCode   string `json:"reason_code"`
	MissingHours int    `json:"missing_hours"`
}

// MissingDiagnosticAudience describes a group or subgroup expected in an item.
type MissingDiagnosticAudience struct {
	Group    string `json:"group"`
	Division string `json:"division,omitempty"`
	Part     uint8  `json:"part,omitempty"`
}

// MissingDiagnosticItem describes the uncovered hours for a block or course term.
type MissingDiagnosticItem struct {
	Scope           string                      `json:"scope"`
	LessonID        int64                       `json:"lesson_id,omitempty"`
	ItemID          int64                       `json:"item_id"`
	MissingHours    int                         `json:"missing_hours"`
	Discipline      string                      `json:"discipline"`
	Kind            string                      `json:"kind"`
	TeacherNames    []string                    `json:"teacher_names"`
	AudienceMembers []MissingDiagnosticAudience `json:"audience_members"`
	ReasonCode      string                      `json:"reason_code"`
	Reason          string                      `json:"reason"`
	SourceStatus    string                      `json:"source_status"`
}

// ExplainMissingHours uses the exact same included occurrences and delivered
// hours as SemesterWorkloadCoverage. Series shortfall is not distributed
// over its unplaced occurrences: a series can be short with no unplaced row.
func ExplainMissingHours(s *engine.Schedule, layer engine.StudyFormLayer, observed bool) *MissingDiagnostic {
	if s == nil || s.Semester == nil {
		return nil
	}
	out := &MissingDiagnostic{Layer: layer, Items: []MissingDiagnosticItem{}, ByReason: []MissingDiagnosticTotal{}}
	series := make(map[int64]int, len(s.Semester.CourseTerms))
	sample := make(map[int64]int32, len(s.Semester.CourseTerms))
	for _, c := range s.Semester.CourseTerms {
		series[c.ItemID] = 0
	}
	add := func(scope string, i int32, item int64, hours int, code, message string) {
		it := MissingDiagnosticItem{Scope: scope, ItemID: item, MissingHours: hours, ReasonCode: code, Reason: message, SourceStatus: "unknown",
			TeacherNames: []string{}, AudienceMembers: []MissingDiagnosticAudience{}}
		if i >= 0 {
			l := s.P.Lessons[i]
			if scope == "lesson" {
				it.LessonID = int64(l.ID)
			}
			it.Discipline = s.P.Disciplines[l.Discipline].Name
			it.Kind = l.Kind
			if kind := s.Semester.Plans[i].EventKind; kind != "" {
				it.Kind = kind
			}
			for _, j := range l.Teachers {
				it.TeacherNames = append(it.TeacherNames, s.P.Teachers[j].Name)
			}
			for _, j := range l.Units {
				u := s.P.Units[j]
				a := MissingDiagnosticAudience{Group: s.P.Groups[u.Group].Name}
				if u.Division != engine.None {
					a.Division = s.P.DivisionName(u.Division)
					a.Part = u.Part
				}
				it.AudienceMembers = append(it.AudienceMembers, a)
			}
		}
		out.Items = append(out.Items, it)
		out.TotalHours += hours
	}
	for i, p := range s.Semester.Plans {
		if p.Duration == 0 {
			continue
		}
		l := int32(i)
		missing := needsPlacement(s, l)
		if _, inSeries := series[p.SeriesID]; inSeries {
			if _, ok := sample[p.SeriesID]; !ok {
				sample[p.SeriesID] = l
			}
			if !missing {
				a := s.Assignment(l)
				series[p.SeriesID] += 2 * a.Length() * bits.OnesCount64(a.Weeks)
			}
			continue
		}
		if missing && p.Hours > 0 {
			code, why := missingCode(s, l, observed)
			add("lesson", l, p.SeriesID, p.Hours, code, why)
		}
	}
	for _, c := range s.Semester.CourseTerms {
		if h := c.RequiredHours - series[c.ItemID]; h > 0 {
			l, ok := sample[c.ItemID]
			if !ok {
				l = -1
			}
			if l >= 0 && s.Semester.Plans[l].ExternalPEOnHold {
				add("series", l, c.ItemID, h, "external_pe_reconciliation", externalPEReconciliation)
			} else {
				add("series", l, c.ItemID, h, "series_shortfall", "По учебной серии запланировано меньше часов, чем требуется по её учебному плану")
			}
		}
	}
	grouped := map[string]int{}
	for _, r := range out.Items {
		grouped[r.ReasonCode] += r.MissingHours
	}
	for code, h := range grouped {
		out.ByReason = append(out.ByReason, MissingDiagnosticTotal{code, h})
	}
	sort.Slice(out.ByReason, func(i, j int) bool { return out.ByReason[i].ReasonCode < out.ByReason[j].ReasonCode })
	return out
}

const externalPEReconciliation = "ОФП уже есть во внешнем расписании; часы учебной нагрузки не зачтены без сверки, второе занятие не создаётся"

func missingCode(s *engine.Schedule, l int32, observed bool) (string, string) {
	p := s.Semester.Plans[l]
	if p.ExternalPEOnHold {
		return "external_pe_reconciliation", externalPEReconciliation
	}
	if s.LessonRequiresRoom(l) && len(p.Rooms) == 0 {
		return "room_domain_empty", "Нет аудитории нужного типа, вместимости или оборудования"
	}
	if s.Assignment(l).Placed {
		return "missing_room", "Время назначено, но обязательная аудитория не назначена"
	}
	if observed {
		why := s.MissingReasons[s.P.Lessons[l].ID]
		switch {
		case strings.HasPrefix(why, "Ни один слот"), strings.HasPrefix(why, "Для обеих подгрупп"):
			return "slot_domain_empty", why
		case strings.HasPrefix(why, "Поиск завершился"):
			return "search_cutoff", why
		case strings.HasPrefix(why, "Допустимые слоты исключены"):
			return "blocked_observed", why
		}
	}
	return "unknown", "Для этой версии точная причина не зафиксирована"
}
