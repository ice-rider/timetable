// Package compiler prepares in-memory candidate domains for exact-week generation.
package compiler

import (
	"context"
	"fmt"
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
)

// Candidate pairs the proposed times for a task with the eligible rooms for each lesson.
type Candidate struct {
	Assignments [2]engine.Assignment
	Rooms       [2][]int32
}

// Task groups one lesson or an alternating pair with its available placement options.
type Task struct {
	Lessons [2]int32
	Count   int
	Options []Candidate
	Weekday bool
	Fixed   bool
}

// CompiledProblem is prepared once per input and shared read-only by search workers.
type CompiledProblem struct {
	Semester     *engine.Semester
	Tasks        []Task
	EmptyDomains []domain.LessonID
}

// Compile prepares semester search domains and reports lessons that have no candidate placements.
func Compile(ctx context.Context, p *engine.Problem, cfg engine.SemesterConfig) (*CompiledProblem, error) {
	semester, err := engine.BuildSemester(p, cfg)
	if err != nil {
		return nil, err
	}
	empty := engine.NewSchedule(p)
	empty.Semester = semester
	tasks, err := candidates(ctx, empty)
	if err != nil {
		return nil, err
	}
	hasFixed := false
	for _, plan := range semester.Plans {
		if plan.Fixed == nil {
			continue
		}
		hasFixed = true
		index, _ := p.LessonIndex(plan.OccurrenceID)
		if err := empty.Set(index, *plan.Fixed); err != nil {
			return nil, err
		}
	}
	if hasFixed {
		for _, issue := range hard.Check(empty, hard.Policy{hard.H7Completeness: hard.Off}) {
			switch issue.Rule {
			case hard.H1TeacherBusy, hard.H2GroupBusy, hard.H3RoomBusy:
				return nil, fmt.Errorf("fixed events conflict (%s)", issue.Rule)
			}
		}
	}
	result := &CompiledProblem{Semester: semester, Tasks: tasks}
	for _, task := range tasks {
		if len(task.Options) == 0 {
			for _, index := range task.Lessons[:task.Count] {
				result.EmptyDomains = append(result.EmptyDomains, p.Lessons[index].ID)
			}
		}
	}
	return result, nil
}

func candidates(ctx context.Context, s *engine.Schedule) ([]Task, error) {
	var tasks []Task
	slots := make([]domain.Slot, 0, int(s.P.Grid.Days)*int(s.P.Grid.PeriodsPerDay))
	for day := domain.Day(0); uint8(day) < s.P.Grid.Days; day++ {
		for period := uint8(1); period <= s.P.Grid.PeriodsPerDay; period++ {
			slots = append(slots, domain.Slot{Day: day, Period: period, Parity: domain.EveryWeek})
		}
	}
	for i, plan := range s.Semester.Plans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if plan.Duration == 0 {
			continue
		}
		task := Task{Lessons: [2]int32{int32(i), engine.None}, Count: 1, Fixed: plan.Fixed != nil}
		var partner engine.LessonPlan
		if plan.Partner != 0 {
			j, _ := s.P.LessonIndex(plan.Partner)
			if int(j) < i {
				continue
			}
			task.Lessons[1], task.Count = j, 2
			partner = s.Semester.Plans[j]
		}
		if plan.ExternalPEOnHold || task.Count == 2 && partner.ExternalPEOnHold {
			tasks = append(tasks, task)
			continue
		}
		for _, slot := range slots {
			if slot.Day > domain.Saturday && !task.Fixed {
				continue
			}
			if task.Fixed && (slot.Day != plan.Fixed.Slot.Day || slot.Period != plan.Fixed.Slot.Period) {
				continue
			}
			for _, r := range plan.Recurrence {
				a := plan.Assignment(slot, engine.None, r)
				var fixedRoom *int32
				if task.Fixed {
					a = *plan.Fixed
					fixedRoom = &plan.Fixed.Room
				}
				rooms := eligibleRooms(s, int32(i), a, fixedRoom)
				if len(rooms) == 0 {
					continue
				}
				opt := Candidate{Assignments: [2]engine.Assignment{a, {}}, Rooms: [2][]int32{rooms, nil}}
				if task.Count == 1 {
					task.Options = append(task.Options, opt)
				}
				if task.Count == 2 {
					for _, r2 := range partner.Recurrence {
						b := partner.Assignment(slot, engine.None, r2)
						if a.Weeks&b.Weeks != 0 {
							continue
						}
						rooms2 := eligibleRooms(s, task.Lessons[1], b, nil)
						if len(rooms2) == 0 {
							continue
						}
						opt.Assignments[1], opt.Rooms[1] = b, rooms2
						task.Options = append(task.Options, opt)
					}
				}
			}
		}
		task.Weekday = slices.ContainsFunc(task.Options, func(o Candidate) bool { return o.Assignments[0].Slot.Day < domain.Saturday })
		if task.Fixed && len(task.Options) == 0 {
			return nil, fmt.Errorf("fixed event lesson %d has no valid slot or room", s.P.Lessons[i].ID)
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func eligibleRooms(s *engine.Schedule, l int32, a engine.Assignment, fixed *int32) []int32 {
	plan := s.Semester.Plans[l]
	if s.CanSet(l, a) != nil || s.Semester.BlocksExternalPE(l, a) {
		return nil
	}
	cells := a.AvailabilityCells(s.P.Grid)
	for _, cell := range cells {
		if s.P.TeamUnavailable(&s.P.Lessons[l], cell) {
			return nil
		}
	}
	if !s.LessonRequiresRoom(l) {
		if plan.Allows(a) && (fixed == nil || *fixed == engine.None) {
			return []int32{engine.None}
		}
		return nil
	}
	var rooms []int32
	for _, room := range plan.Rooms {
		if fixed != nil && room != *fixed {
			continue
		}
		a.Room = room
		if plan.Allows(a) && !slices.ContainsFunc(cells, func(cell int) bool { return s.P.RoomAvail(room, cell) == engine.Unavailable }) {
			rooms = append(rooms, room)
		}
	}
	return rooms
}
