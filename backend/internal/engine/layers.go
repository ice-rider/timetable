package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

// StudyFormLayer identifies the cumulative audience of one generation layer.
type StudyFormLayer string

// Study-form layers progressively extend generation from full-time groups to all forms of study.
const (
	LayerFullTime            StudyFormLayer = "full_time"
	LayerFullTimeAndPartTime StudyFormLayer = "full_time_part_time"
	LayerAllForms            StudyFormLayer = "all_forms"
)

// Forms lists the study forms included in this layer and returns an error for an unknown layer.
func (l StudyFormLayer) Forms() ([]string, error) {
	switch l {
	case LayerFullTime:
		return []string{"full_time"}, nil
	case LayerFullTimeAndPartTime:
		return []string{"full_time", "part_time"}, nil
	case LayerAllForms:
		return []string{"full_time", "part_time", "correspondence"}, nil
	default:
		return nil, fmt.Errorf("unknown study form layer %q", l)
	}
}

// ErrNoLayerGroups indicates that the selected study forms contain no groups.
var ErrNoLayerGroups = errors.New("study form layer contains no groups")

// FilterStudyForms returns a new problem containing only groups in forms and the
// curriculum audience units belonging to those groups. Persistent IDs stay stable.
func FilterStudyForms(p *Problem, forms ...string) (*Problem, error) {
	if len(forms) == 0 {
		return nil, errors.New("at least one study form is required")
	}
	formSet := map[string]bool{}
	for _, form := range forms {
		switch form {
		case "full_time", "part_time", "correspondence":
			formSet[form] = true
		default:
			return nil, fmt.Errorf("unknown study form %q", form)
		}
	}
	in := Input{
		Grid: p.Grid, Faculties: slices.Clone(p.Faculties), Departments: slices.Clone(p.Departments),
		DepartmentAliases: slices.Clone(p.DepartmentAliases), MaxLessonsPerDay: p.MaxLessonsPerDay,
		Buildings: slices.Clone(p.Buildings), Disciplines: slices.Clone(p.Disciplines),
	}
	groupIDs := map[int32]domain.GroupID{}
	for i, group := range p.Groups {
		if !formSet[group.StudyForm] {
			continue
		}
		groupIDs[int32(i)] = group.ID
		in.Groups = append(in.Groups, group)
	}
	if len(in.Groups) == 0 {
		return nil, ErrNoLayerGroups
	}
	for _, room := range p.Rooms {
		in.Rooms = append(in.Rooms, RoomInput{
			ID: room.ID, Name: room.Name, Building: p.Buildings[room.Building].ID, Type: room.Type,
			Capacity: room.Capacity, Equipment: slices.Clone(room.Equipment), DepartmentKeys: slices.Clone(room.DepartmentKeys),
			Shared: room.Shared, Avail: availabilityInput(p.Grid, room.Avail),
		})
	}
	for _, teacher := range p.Teachers {
		in.Teachers = append(in.Teachers, TeacherInput{
			ID: teacher.ID, Name: teacher.Name, DepartmentKeys: slices.Clone(teacher.DepartmentKeys),
			DatedBlocks: slices.Clone(teacher.DatedBlocks), Avail: availabilityInput(p.Grid, teacher.Avail),
		})
	}
	seenSubgroups := map[domain.Member]bool{}
	for _, unit := range p.Units {
		groupID, ok := groupIDs[unit.Group]
		if !ok || unit.Division == None {
			continue
		}
		member := domain.Subgroup(groupID, p.DivisionName(unit.Division), unit.Part)
		if seenSubgroups[member] {
			continue
		}
		seenSubgroups[member] = true
		in.Subgroups = append(in.Subgroups, SubgroupInput{Group: groupID, Division: member.Division, Part: member.Part, Size: unit.Size})
	}
	for _, lesson := range p.Lessons {
		audience := make(domain.Audience, 0, len(lesson.Units))
		for _, ui := range lesson.Units {
			unit := p.Units[ui]
			groupID, ok := groupIDs[unit.Group]
			if !ok {
				continue
			}
			if unit.Division == None {
				audience = append(audience, domain.WholeGroup(groupID))
			} else {
				audience = append(audience, domain.Subgroup(groupID, p.DivisionName(unit.Division), unit.Part))
			}
		}
		if len(audience) == 0 {
			continue
		}
		teachers := make([]domain.TeacherID, 0, len(lesson.Teachers))
		for _, ti := range lesson.Teachers {
			teachers = append(teachers, p.Teachers[ti].ID)
		}
		var leadTeacher domain.TeacherID
		if lesson.Teacher != None {
			leadTeacher = p.Teachers[lesson.Teacher].ID
		}
		in.Lessons = append(in.Lessons, LessonInput{
			ID: lesson.ID, Item: lesson.Item, PreferredSlots: slices.Clone(lesson.PreferredSlots), DisplayRoom: lesson.DisplayRoom,
			DepartmentKey: lesson.DepartmentKey, Discipline: p.Disciplines[lesson.Discipline].ID, Kind: lesson.Kind,
			Teacher: leadTeacher, TeacherIDs: teachers, TeacherMode: lesson.TeacherMode,
			Audience: audience, SemesterHours: lesson.SemesterHours, Sequence: lesson.Sequence, Biweekly: lesson.Biweekly, DraftReserve: lesson.DraftReserve,
			RequiredEquipment: slices.Clone(lesson.RequiredEquipment), LocationKind: lesson.LocationKind, RoomType: lesson.RoomType,
		})
	}
	filtered, err := NewProblem(in)
	if err != nil {
		return nil, err
	}
	filtered.ExternalPE = cloneExternalPE(p.ExternalPE)
	filtered.PeriodTimes = slices.Clone(p.PeriodTimes)
	return filtered, nil
}

func availabilityInput(grid domain.Grid, availability []Availability) []SlotAvailability {
	var out []SlotAvailability
	for day := 0; uint8(day) < grid.Days; day++ {
		for period := uint8(1); period <= grid.PeriodsPerDay; period++ {
			for _, parity := range []domain.Parity{domain.OddWeek, domain.EvenWeek} {
				slot := domain.Slot{Day: domain.Day(day), Period: period, Parity: parity}
				cell := grid.Cells(slot)[0]
				if len(availability) > cell && availability[cell] != Available {
					out = append(out, SlotAvailability{Slot: slot, Status: availability[cell]})
				}
			}
		}
	}
	return out
}

// FilterSemesterConfig keeps only rules and fixed events belonging to a given
// layer without mutating the source calendar snapshot.
func FilterSemesterConfig(cfg SemesterConfig, p *Problem) SemesterConfig {
	lessonIDs := make(map[domain.LessonID]bool, len(p.Lessons))
	items := make(map[int64]bool)
	groups := make(map[domain.GroupID]bool, len(p.Groups))
	for _, lesson := range p.Lessons {
		lessonIDs[lesson.ID] = true
		items[lesson.Item] = true
	}
	for _, group := range p.Groups {
		groups[group.ID] = true
	}
	cfg.CourseTerms = maps.Clone(cfg.CourseTerms)
	maps.DeleteFunc(cfg.CourseTerms, func(item int64, _ CourseTerm) bool { return !items[item] })
	cfg.Fixed = slices.DeleteFunc(slices.Clone(cfg.Fixed), func(f FixedLesson) bool { return !lessonIDs[f.Lesson] })
	cfg.Alternating = slices.DeleteFunc(slices.Clone(cfg.Alternating), func(pair [2]int64) bool {
		return !lessonIDs[domain.LessonID(pair[0])] || !lessonIDs[domain.LessonID(pair[1])]
	})
	cfg.StandaloneLabs = slices.DeleteFunc(slices.Clone(cfg.StandaloneLabs), func(id int64) bool { return !lessonIDs[domain.LessonID(id)] })
	cfg.Rules = slices.DeleteFunc(slices.Clone(cfg.Rules), func(rule SlotRule) bool {
		return rule.Item != 0 && !items[rule.Item] || rule.Group != 0 && !groups[rule.Group]
	})
	return cfg
}

// FilterScheduleStudyForms projects a saved cumulative schedule to its layer,
// preserving stable lesson and room identifiers and the original calendar.
func FilterScheduleStudyForms(source *Schedule, forms ...string) (*Schedule, error) {
	p, err := FilterStudyForms(source.P, forms...)
	if err != nil {
		return nil, err
	}
	result := NewSchedule(p)
	result.TeachingWeeks = slices.Clone(source.TeachingWeeks)
	result.MissingReasons = maps.Clone(source.MissingReasons)
	if source.Semester != nil {
		result.Semester, err = BuildSemester(p, FilterSemesterConfig(source.Semester.Config, p))
		if err != nil {
			return nil, err
		}
		result.Semester.MoreDays = maps.Clone(source.Semester.MoreDays)
	}
	for i, lesson := range p.Lessons {
		before, ok := source.P.LessonIndex(lesson.ID)
		if !ok {
			return nil, fmt.Errorf("missing lesson %d in source schedule", lesson.ID)
		}
		assignment := source.Assignment(before)
		if assignment.Room != None {
			r, ok := p.RoomIndex(source.P.Rooms[assignment.Room].ID)
			if !ok {
				return nil, fmt.Errorf("missing room in source schedule")
			}
			assignment.Room = r
		}
		if err := result.Set(int32(i), assignment); err != nil {
			return nil, err
		}
	}
	return result, nil
}
