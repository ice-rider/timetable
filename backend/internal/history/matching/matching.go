// Package matching proposes conservative links between historical entries and
// current dataset activities. Proposals are never optimizer inputs.
package matching

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// Historical describes an imported timetable entry and the source cells from which it was read.
type Historical struct {
	ID         string      `json:"id"`
	Format     string      `json:"format,omitempty"`
	Date       *time.Time  `json:"date,omitempty"`
	DateLabel  string      `json:"date_label,omitempty"`
	WeekLabel  string      `json:"week_label,omitempty"`
	Parity     string      `json:"parity,omitempty"`
	ActivityID string      `json:"activity_id,omitempty"`
	Day        string      `json:"day,omitempty"`
	Period     int         `json:"period,omitempty"`
	StartTime  string      `json:"start_time,omitempty"`
	EndTime    string      `json:"end_time,omitempty"`
	Group      string      `json:"group,omitempty"`
	Discipline string      `json:"discipline,omitempty"`
	Kind       string      `json:"kind,omitempty"`
	Audience   string      `json:"audience,omitempty"`
	Room       string      `json:"room,omitempty"`
	Teachers   []string    `json:"teachers,omitempty"`
	SourceRef  SourceRef   `json:"source_ref,omitempty"`
	SourceRefs []SourceRef `json:"source_refs,omitempty"`
}

// SourceRef identifies the original worksheet row and cell.
type SourceRef struct {
	Sheet  string `json:"sheet,omitempty"`
	Row    int    `json:"row,omitempty"`
	Column string `json:"column,omitempty"`
}

// Activity is a current curriculum lesson projected into the fields used for historical matching.
type Activity struct {
	ID         string   `json:"activity_id"`
	Name       string   `json:"name"`
	Group      string   `json:"group"`
	Discipline string   `json:"discipline"`
	Kind       string   `json:"kind"`
	Audience   string   `json:"audience"`
	Room       string   `json:"room,omitempty"`
	Teachers   []string `json:"teachers"`
}

// State distinguishes a proposed match from a confirmed link or an unmatched entry.
type State string

// Match states distinguish candidate links awaiting review from confirmed and unmatched entries.
const (
	Proposed  State = "proposed"
	Confirmed State = "confirmed"
	Unmatched State = "unmatched"
)

// Proposal records a historical entry's match state, candidate activity, and confidence.
type Proposal struct {
	HistoricalID string  `json:"historical_id"`
	ActivityID   string  `json:"activity_id,omitempty"`
	State        State   `json:"state"`
	Confidence   float64 `json:"confidence"`
}

// Propose returns only unique, exact semantic matches. Fuzzy names/codes and
// homonyms intentionally remain unresolved until a person confirms them.
func Propose(old Historical, candidates []Activity) []Proposal {
	if old.ActivityID != "" {
		for _, candidate := range candidates {
			if candidate.ID == old.ActivityID && semanticCompatible(old, candidate) {
				return []Proposal{{HistoricalID: old.ID, ActivityID: candidate.ID, State: Proposed, Confidence: 1}}
			}
		}
		return []Proposal{{HistoricalID: old.ID, State: Unmatched}}
	}
	// Audience is required independently of group names. It distinguishes a
	// whole group from a subgroup or a partial stream when the source provides it.
	if norm(old.Group) == "" || norm(old.Audience) == "" || norm(old.Discipline) == "" || norm(old.Kind) == "" {
		return []Proposal{{HistoricalID: old.ID, State: Unmatched}}
	}
	var found []Proposal
	for _, c := range candidates {
		if semanticCompatible(old, c) {
			found = append(found, Proposal{HistoricalID: old.ID, ActivityID: c.ID, State: Proposed, Confidence: 1})
		}
	}
	if len(found) != 1 {
		return []Proposal{{HistoricalID: old.ID, State: Unmatched}}
	}
	return found
}

// ActivitiesFromProblem projects the active curriculum into the fields used
// for conservative historical matching. The activity ID is the lesson ID.
func ActivitiesFromProblem(p *engine.Problem) []Activity {
	if p == nil {
		return nil
	}
	activities := make([]Activity, 0, len(p.Lessons))
	for _, lesson := range p.Lessons {
		groups := make(map[string]string)
		audience := make([]string, 0, len(lesson.Units))
		for _, unitIndex := range lesson.Units {
			if unitIndex < 0 || int(unitIndex) >= len(p.Units) {
				continue
			}
			unit := p.Units[unitIndex]
			if unit.Group < 0 || int(unit.Group) >= len(p.Groups) {
				continue
			}
			group := p.Groups[unit.Group].Name
			groups[norm(group)] = group
			member := group
			if unit.Division != engine.None {
				member = fmt.Sprintf("%s/%s/%d", group, p.DivisionName(unit.Division), unit.Part)
			}
			audience = append(audience, member)
		}
		groupNames := make([]string, 0, len(groups))
		for _, name := range groups {
			groupNames = append(groupNames, name)
		}
		sort.Slice(groupNames, func(i, j int) bool { return norm(groupNames[i]) < norm(groupNames[j]) })
		discipline := ""
		if lesson.Discipline >= 0 && int(lesson.Discipline) < len(p.Disciplines) {
			discipline = p.Disciplines[lesson.Discipline].Name
		}
		teachers := make([]string, 0, len(lesson.Teachers))
		for _, teacherIndex := range lesson.Teachers {
			if teacherIndex >= 0 && int(teacherIndex) < len(p.Teachers) {
				teachers = append(teachers, p.Teachers[teacherIndex].Name)
			}
		}
		activities = append(activities, Activity{
			ID: fmt.Sprint(lesson.ID), Name: activityName(discipline, lesson.Kind), Group: strings.Join(groupNames, ";"),
			Audience: canonicalAudience(audience), Discipline: discipline,
			Kind: canonicalKind(lesson.Kind), Teachers: teachers, Room: lesson.DisplayRoom,
		})
	}
	return activities
}

// CandidateActivities returns active activities with exact group, discipline,
// and kind fields and no conflict with other supplied semantic fields.
func CandidateActivities(old Historical, activities []Activity) []Activity {
	if old.ActivityID != "" {
		for _, activity := range activities {
			if activity.ID == old.ActivityID && semanticCompatible(old, activity) {
				return []Activity{activity}
			}
		}
		return nil
	}
	if norm(old.Group) == "" || norm(old.Discipline) == "" || norm(old.Kind) == "" {
		return nil
	}
	var candidates []Activity
	for _, activity := range activities {
		if sameMembers(old.Group, activity.Group) && exact(old.Discipline, activity.Discipline) &&
			exact(canonicalKind(old.Kind), canonicalKind(activity.Kind)) && semanticCompatible(old, activity) {
			candidates = append(candidates, activity)
		}
	}
	return candidates
}

func semanticCompatible(old Historical, candidate Activity) bool {
	if old.Group != "" && !sameMembers(old.Group, candidate.Group) {
		return false
	}
	if old.Discipline != "" && !exact(old.Discipline, candidate.Discipline) {
		return false
	}
	if old.Kind != "" && !exact(canonicalKind(old.Kind), canonicalKind(candidate.Kind)) {
		return false
	}
	if old.Audience != "" && !sameMembers(old.Audience, candidate.Audience) {
		return false
	}
	if len(old.Teachers) > 0 && !sameSet(old.Teachers, candidate.Teachers) {
		return false
	}
	if old.Room != "" && !compatibleRoom(old.Room, candidate.Room) {
		return false
	}
	return true
}

func activityName(discipline, kind string) string {
	if discipline == "" {
		return kind
	}
	if kind == "" {
		return discipline
	}
	return discipline + " — " + kind
}

// canonicalAudience sorts members while retaining subgroup identity.
func canonicalAudience(members []string) string {
	sort.Slice(members, func(i, j int) bool { return norm(members[i]) < norm(members[j]) })
	return strings.Join(members, ";")
}

func canonicalKind(kind string) string {
	switch norm(kind) {
	case "lecture", "лекция", "лекции":
		return "lecture"
	case "practice", "practical", "seminar", "практика", "практические занятия", "семинар":
		return "seminar"
	case "lab", "laboratory", "лабораторная", "лабораторные занятия":
		return "lab"
	default:
		return norm(kind)
	}
}

func exact(a, b string) bool { return norm(a) != "" && norm(a) == norm(b) }
func norm(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, strings.Join(strings.Fields(s), " "))
}
func sameMembers(a, b string) bool {
	if norm(a) == "" || norm(b) == "" {
		return false
	}
	left, right := strings.Split(a, ";"), strings.Split(b, ";")
	for i := range left {
		left[i] = norm(left[i])
	}
	for i := range right {
		right[i] = norm(right[i])
	}
	sort.Strings(left)
	sort.Strings(right)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] == "" || left[i] != right[i] {
			return false
		}
	}
	return true
}
func compatibleRoom(a, b string) bool { return norm(a) == norm(b) || norm(a) == "" || norm(b) == "" }
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, v := range a {
		seen[norm(v)]++
	}
	for _, v := range b {
		k := norm(v)
		if seen[k] == 0 {
			return false
		}
		seen[k]--
	}
	return true
}
