package main

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// curriculumSignature compares source and candidate semantic rows but is never
// included in the exported report. Array keys avoid delimiter collisions.
type curriculumSignature struct {
	Discipline string
	Kind       string
	RoomType   string
	Location   domain.LocationKind
	Hours      int
	Teachers   []string
	Audience   []curriculumAudience
}
type curriculumAudience struct {
	Group    string
	Division string
	Part     int
}

func workloadMatches(p *engine.Problem, input seed.PortableDataset) bool {
	if int(p.Grid.Days) != input.TimeGrid.Days || int(p.Grid.PeriodsPerDay) != input.TimeGrid.PeriodsPerDay || len(p.Groups) != len(input.Groups) {
		return false
	}
	groups := map[string]seed.PortableGroup{}
	for _, g := range input.Groups {
		groups[strings.TrimSpace(g.Key)] = g
	}
	for _, g := range p.Groups {
		want, ok := groups[g.Name]
		form, formErr := domain.NormalizeStudyForm(want.StudyForm)
		if !ok || formErr != nil || want.Course != g.Course || want.Size != g.Size ||
			form != g.StudyForm || strings.TrimSpace(want.CalendarKey) != g.CalendarKey {
			return false
		}
	}
	discipline, teachers := map[string]string{}, map[string]string{}
	for _, d := range input.Disciplines {
		discipline[d.Key] = strings.TrimSpace(d.Name)
	}
	for _, t := range input.Teachers {
		name := strings.TrimSpace(t.ShortName)
		if name == "" {
			name = strings.TrimSpace(t.FullName)
		}
		teachers[t.Key] = name
	}

	expected := map[string]int{}
	for _, item := range input.CurriculumItems {
		signature := curriculumSignature{
			Discipline: discipline[item.Discipline], Kind: string(item.Kind), RoomType: item.RoomType,
			Location: domain.LocationKind(item.LocationKind).Effective(), Hours: item.SemesterHours,
		}
		teacherKeys := item.TeacherIDs
		if len(teacherKeys) == 0 && item.Teacher != "" {
			teacherKeys = []string{item.Teacher}
		}
		for _, key := range teacherKeys {
			signature.Teachers = append(signature.Teachers, teachers[key])
		}
		for _, member := range item.Audience {
			signature.Audience = append(signature.Audience, curriculumAudience{
				Group: strings.TrimSpace(member.Group), Division: strings.TrimSpace(member.Division), Part: member.Part,
			})
		}
		expected[curriculumKey(signature)]++
	}
	seen := map[int64]bool{}
	for _, lesson := range p.Lessons {
		if seen[lesson.Item] {
			continue // An item may project to multiple recurrence candidates.
		}
		seen[lesson.Item] = true
		sig := curriculumSignature{
			Discipline: strings.TrimSpace(p.Disciplines[lesson.Discipline].Name), Kind: lesson.Kind, RoomType: lesson.RoomType,
			Location: lesson.LocationKind.Effective(), Hours: lesson.SemesterHours,
		}
		for _, i := range lesson.Teachers {
			sig.Teachers = append(sig.Teachers, p.Teachers[i].Name)
		}
		for _, i := range lesson.Units {
			unit := p.Units[i]
			sig.Audience = append(sig.Audience, curriculumAudience{
				Group: p.Groups[unit.Group].Name, Division: p.DivisionName(unit.Division), Part: int(unit.Part),
			})
		}
		key := curriculumKey(sig)
		if expected[key] == 0 {
			return false
		}
		expected[key]--
	}
	return len(seen) == len(input.CurriculumItems)
}

func curriculumKey(s curriculumSignature) string {
	slices.Sort(s.Teachers)
	s.Teachers = slices.Compact(s.Teachers)
	slices.SortFunc(s.Audience, func(a, b curriculumAudience) int {
		if x := strings.Compare(a.Group, b.Group); x != 0 {
			return x
		}
		if x := strings.Compare(a.Division, b.Division); x != 0 {
			return x
		}
		return a.Part - b.Part
	})
	s.Audience = slices.Compact(s.Audience)
	raw, _ := json.Marshal(s) // The signature only contains JSON scalar types.
	return string(raw)
}

func periodTimesMatch(actual []db.Period, expected []seed.PortablePeriod) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i, x := range expected {
		start, startErr := time.Parse("15:04", x.Start)
		end, endErr := time.Parse("15:04", x.End)
		if startErr != nil || endErr != nil || actual[i].Number != int16(x.Number) ||
			!actual[i].StartsAt.Valid || !actual[i].EndsAt.Valid ||
			actual[i].StartsAt.Microseconds != int64(start.Hour()*60+start.Minute())*60_000_000 ||
			actual[i].EndsAt.Microseconds != int64(end.Hour()*60+end.Minute())*60_000_000 {
			return false
		}
	}
	return true
}
