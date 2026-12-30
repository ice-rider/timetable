package generation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/layered"
)

func readSemester(path string) (cfg engine.SemesterConfig, resultErr error) {
	f, err := os.Open(path)
	if err != nil {
		return cfg, fmt.Errorf("open local semester configuration: %w", err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close local semester configuration: %w", err))
		}
	}()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("invalid local semester configuration: %w", err)
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("semester configuration must contain one JSON object")
	}
	return cfg, nil
}

// Four-day feasibility is checked using each teacher's own permitted blocks.
// A truncated search leaves the limit in force.
func needsMoreDays(ctx context.Context, tasks []compiler.Task) bool {
	if len(tasks) <= 4 || slices.ContainsFunc(tasks, func(t compiler.Task) bool { return len(t.Options) == 0 }) {
		return false
	}
	slices.SortStableFunc(tasks, func(a, b compiler.Task) int { return len(a.Options) - len(b.Options) })
	var occupied [7][17]uint64
	var attempts int
	var unknown bool
	var fits func(int, uint8) bool
	fits = func(i int, days uint8) bool {
		if i == len(tasks) {
			return true
		}
		if attempts >= 100000 || ctx.Err() != nil {
			unknown = true
			return false
		}
		task := tasks[i]
		for _, option := range task.Options {
			attempts++
			day := option.Assignments[0].Slot.Day
			next := days | 1<<day
			if bits.OnesCount8(next) > 4 {
				continue
			}
			conflict := false
			for _, a := range option.Assignments[:task.Count] {
				for k := range a.Length() {
					if occupied[day][int(a.Slot.Period)+k]&a.Weeks != 0 {
						conflict = true
						break
					}
				}
			}
			if conflict {
				continue
			}
			for _, a := range option.Assignments[:task.Count] {
				for k := range a.Length() {
					occupied[day][int(a.Slot.Period)+k] |= a.Weeks
				}
			}
			if fits(i+1, next) {
				return true
			}
			for _, a := range option.Assignments[:task.Count] {
				for k := range a.Length() {
					occupied[day][int(a.Slot.Period)+k] &^= a.Weeks
				}
			}
			if unknown {
				return false
			}
		}
		return false
	}
	return !fits(0, 0) && !unknown
}

type semesterAttempt struct {
	s               *engine.Schedule
	teachers        [][]int32
	groups          [][]int32
	roomWeeks       [][]uint64
	historicalRooms preferences.Set
}

func newSemesterAttempt(p *engine.Problem, sem *engine.Semester) *semesterAttempt {
	s := engine.NewSchedule(p)
	s.Semester = sem
	roomWeeks := make([][]uint64, len(p.Rooms))
	for i := range roomWeeks {
		roomWeeks[i] = make([]uint64, p.Grid.TimeCount())
	}
	return &semesterAttempt{s: s, teachers: make([][]int32, len(p.Teachers)), groups: make([][]int32, len(p.Groups)), roomWeeks: roomWeeks}
}

func (a *semesterAttempt) place(l int32, v engine.Assignment) {
	if err := a.s.Set(l, v); err != nil {
		return
	}
	if v.Room != engine.None {
		for offset := range v.Length() {
			slot := v.Slot
			slot.Period += uint8(offset)
			a.roomWeeks[v.Room][a.s.P.Grid.TimeIndex(slot)] |= v.WeekMask()
		}
	}
	for _, t := range a.s.P.Lessons[l].Teachers {
		a.teachers[t] = append(a.teachers[t], l)
	}
	for _, unit := range a.s.P.Lessons[l].Units {
		group := a.s.P.Units[unit].Group
		entries := a.groups[group]
		if len(entries) == 0 || entries[len(entries)-1] != l {
			a.groups[group] = append(entries, l)
		}
	}
}

// roomFree checks exact-week occupancy after compiler.Compile has validated
// static room suitability and availability for this candidate.
func (a *semesterAttempt) roomFree(room int32, v engine.Assignment) bool {
	for offset := range v.Length() {
		slot := v.Slot
		slot.Period += uint8(offset)
		if a.roomWeeks[room][a.s.P.Grid.TimeIndex(slot)]&v.WeekMask() != 0 {
			return false
		}
	}
	return true
}

func (a *semesterAttempt) placementIssue(l int32, v engine.Assignment) string {
	return hard.SemesterCandidateIssue(a.s, l, v, a.teachers, a.groups)
}

// Inherited placements never jump past a fixed event, a pin already set in
// this attempt, or newly applicable semester rules.
func (a *semesterAttempt) inherit(l int32, assignment engine.Assignment) {
	p := a.s.P
	if int(l) >= len(p.Lessons) || !assignment.Placed || a.s.Assignment(l).Placed ||
		hard.SemesterPlacementIssue(a.s, l, assignment) != "" || a.placementIssue(l, assignment) != "" {
		return
	}
	if assignment.Room != engine.None && (!a.roomFree(assignment.Room, assignment) ||
		slices.ContainsFunc(assignment.AvailabilityCells(p.Grid), func(cell int) bool { return p.RoomAvail(assignment.Room, cell) == engine.Unavailable })) {
		return
	}
	a.place(l, assignment)
}

func (a *semesterAttempt) selectRooms(task compiler.Task, slot compiler.Candidate, rng *rand.Rand) ([2]engine.Assignment, string) {
	chosen := slot.Assignments
	for i, l := range task.Lessons[:task.Count] {
		if reason := a.placementIssue(l, chosen[i]); reason != "" {
			return chosen, reason
		}
		if !a.s.LessonRequiresRoom(l) {
			chosen[i].Room = engine.None
			continue
		}
		lesson := a.s.P.Lessons[l]
		rooms := slot.Rooms[i]
		ranked := !task.Fixed && a.s.Semester.Config.RuleVersion >= constraints.Current
		if ranked {
			rooms = a.rankedRooms(lesson, chosen[i], rooms, rng)
		}
		start := 0
		if rng != nil && !ranked {
			start = rng.IntN(len(rooms))
		}
		chosen[i].Room = engine.None
		for j := range rooms {
			r := rooms[(start+j)%len(rooms)]
			chosen[i].Room = r
			if a.roomFree(r, chosen[i]) {
				break
			}
			chosen[i].Room = engine.None
		}
		if chosen[i].Room == engine.None {
			return chosen, "занята подходящая аудитория"
		}
	}
	return chosen, ""
}

func (a *semesterAttempt) rankedRooms(lesson engine.Lesson, chosen engine.Assignment, rooms []int32, rng *rand.Rand) []int32 {
	if len(rooms) < 2 {
		return rooms
	}
	order := slices.Clone(rooms)
	if rng != nil {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	}
	type rank struct{ history, department, inferred, transitions, equipment int }
	history := a.historicalRooms[strconv.FormatInt(int64(lesson.ID), 10)]

	ranks := make(map[int32]rank, len(order))
	for _, index := range order {
		room := a.s.P.Rooms[index]
		r := rank{history: -preferences.RoomFrequency(history, room.Name), department: soft.RoomDepartmentRank(lesson, room), equipment: max(0, len(room.Equipment)-len(lesson.RequiredEquipment))}
		if history.InferredRoom {
			r.inferred, r.history = r.history, 0
		}
		for _, teacher := range lesson.Teachers {
			for _, other := range a.teachers[teacher] {
				v := a.s.Assignment(other)
				if v.Room == engine.None || v.Slot.Day != chosen.Slot.Day || v.WeekMask()&chosen.WeekMask() == 0 {
					continue
				}
				adjacent := int(v.Slot.Period)+v.Length() == int(chosen.Slot.Period) ||
					int(chosen.Slot.Period)+chosen.Length() == int(v.Slot.Period)
				if adjacent && a.s.P.Rooms[v.Room].Building != room.Building {
					r.transitions++
				}
			}
		}
		ranks[index] = r
	}
	slices.SortStableFunc(order, func(x, y int32) int {
		a, b := ranks[x], ranks[y]
		if result := cmp.Compare(a.history, b.history); result != 0 {
			return result
		}
		if result := cmp.Compare(a.department, b.department); result != 0 {
			return result
		}
		if result := cmp.Compare(a.inferred, b.inferred); result != 0 {
			return result
		}
		if result := cmp.Compare(a.transitions, b.transitions); result != 0 {
			return result
		}
		return cmp.Compare(a.equipment, b.equipment)
	})
	return order
}

func (a *semesterAttempt) choose(task compiler.Task, slot compiler.Candidate, rng *rand.Rand) bool {
	chosen, reason := a.selectRooms(task, slot, rng)
	if reason != "" {
		return false
	}
	for i, l := range task.Lessons[:task.Count] {
		a.place(l, chosen[i])
	}
	return true
}

// chooseWithLayerRepair tries a bounded local displacement set when a new task
// conflicts with previously placed, movable lessons. It accepts the move only if
// every displaced parent task can be reinserted and no prior load is lost.
func chooseWithLayerRepair(ctx context.Context, a *semesterAttempt, task compiler.Task, slot compiler.Candidate, all []compiler.Task, baseline []engine.Assignment, saturday bool, rng *rand.Rand) (*semesterAttempt, bool) {
	taskByLesson := make([]int, len(a.s.P.Lessons))
	for i := range taskByLesson {
		taskByLesson[i] = -1
	}
	for ti, candidate := range all {
		for _, l := range candidate.Lessons[:candidate.Count] {
			taskByLesson[l] = ti
		}
	}
	taskIndex := taskByLesson[task.Lessons[0]]
	if taskIndex < 0 || all[taskIndex].Fixed {
		return nil, false
	}

	removed := make(map[int]bool)
	var displaced []int
	for range len(all) {
		if ctx.Err() != nil {
			return nil, false
		}
		probe := cloneSemesterAttempt(a, taskByLesson, removed)
		candidate := slot
		valid := true
		for i, l := range task.Lessons[:task.Count] {
			assignment := candidate.Assignments[i]
			if a.s.LessonRequiresRoom(l) {
				if len(candidate.Rooms[i]) == 0 {
					valid = false
					break
				}
				assignment.Room = candidate.Rooms[i][0]
			} else {
				assignment.Room = engine.None
			}
			if err := probe.s.Set(l, assignment); err != nil {
				valid = false
				break
			}
		}
		if !valid {
			return nil, false
		}
		incoming := task.Lessons[:task.Count]
		blockers := map[int]bool{}
		for _, violation := range hard.CheckInvolving(probe.s, hard.Policy{hard.H7Completeness: hard.Off}, incoming...) {
			if violation.Strictness != hard.Hard {
				continue
			}
			for _, l := range violation.Lessons {
				if slices.Contains(incoming, l) {
					continue
				}
				if int(l) >= len(baseline) || !baseline[l].Placed || !a.s.Assignment(l).Placed || a.s.Assignment(l).Pinned {
					return nil, false
				}
				blocker := taskByLesson[l]
				if blocker < 0 || all[blocker].Fixed || blocker == taskIndex {
					return nil, false
				}
				for _, displacedLesson := range all[blocker].Lessons[:all[blocker].Count] {
					if int(displacedLesson) >= len(baseline) || !baseline[displacedLesson].Placed || a.s.Assignment(displacedLesson).Pinned {
						return nil, false
					}
				}
				blockers[blocker] = true
			}
		}
		if len(blockers) == 0 {
			break
		}
		added := false
		for blocker := range blockers {
			if !removed[blocker] {
				removed[blocker] = true
				displaced = append(displaced, blocker)
				added = true
			}
		}
		if !added {
			return nil, false
		}
	}
	if len(displaced) == 0 {
		return nil, false
	}

	trial := cloneSemesterAttempt(a, taskByLesson, removed)
	if !trial.choose(task, slot, rng) {
		return nil, false
	}
	slices.SortStableFunc(displaced, func(x, y int) int {
		if len(all[x].Options) != len(all[y].Options) {
			return len(all[x].Options) - len(all[y].Options)
		}
		return x - y
	})
	for _, index := range displaced {
		if ctx.Err() != nil {
			return nil, false
		}
		displacedTask := all[index]
		options := slices.Clone(displacedTask.Options)
		slices.SortStableFunc(options, func(x, y compiler.Candidate) int {
			return cmp.Compare(candidateChangeCost(a.s.P, displacedTask, baseline, x), candidateChangeCost(a.s.P, displacedTask, baseline, y))
		})
		inserted := false
		for _, option := range options {
			if ctx.Err() != nil {
				return nil, false
			}
			if !saturday && displacedTask.Weekday && option.Assignments[0].Slot.Day == domain.Saturday {
				continue
			}
			option = preferBaselineRooms(displacedTask, baseline, option)
			if trial.choose(displacedTask, option, nil) {
				inserted = true
				break
			}
		}
		if !inserted {
			return nil, false
		}
	}
	for l, before := range baseline {
		if !before.Placed {
			continue
		}
		after := trial.s.Assignment(int32(l))
		if !after.Placed || before.Pinned && after != before {
			return nil, false
		}
	}
	return trial, true
}

func cloneSemesterAttempt(source *semesterAttempt, taskByLesson []int, removed map[int]bool) *semesterAttempt {
	clone := newSemesterAttempt(source.s.P, source.s.Semester)
	clone.historicalRooms = source.historicalRooms
	for l, assignment := range source.s.Assignments() {
		if !assignment.Placed {
			continue
		}
		if removed != nil && l < len(taskByLesson) && taskByLesson[l] >= 0 && removed[taskByLesson[l]] {
			continue
		}
		clone.place(int32(l), assignment)
	}
	return clone
}

func candidateChangeCost(p *engine.Problem, task compiler.Task, baseline []engine.Assignment, candidate compiler.Candidate) float64 {
	var cost float64
	for i, l := range task.Lessons[:task.Count] {
		if int(l) >= len(baseline) {
			continue
		}
		after := candidate.Assignments[i]
		if len(candidate.Rooms[i]) > 0 {
			after.Room = candidate.Rooms[i][0]
		}
		cost += layered.ChangeCost(p, l, baseline[l], after)
	}
	return cost
}

func preferBaselineRooms(task compiler.Task, baseline []engine.Assignment, candidate compiler.Candidate) compiler.Candidate {
	for i, l := range task.Lessons[:task.Count] {
		if int(l) >= len(baseline) || !baseline[l].Placed || candidate.Assignments[i].Slot != baseline[l].Slot {
			continue
		}
		rooms := candidate.Rooms[i]
		if index := slices.Index(rooms, baseline[l].Room); index > 0 {
			rooms = slices.Clone(rooms)
			copy(rooms[1:index+1], rooms[0:index])
			rooms[0] = baseline[l].Room
			candidate.Rooms[i] = rooms
		}
	}
	return candidate
}

type semesterBest struct {
	s                                *engine.Schedule
	hardViolations                   int
	missing, saturday, totalSaturday int
	score                            float64
	changeCost                       float64
	balance                          int
	steps                            int64
}

func (b semesterBest) zero() bool {
	return b.missing == 0 && b.saturday == 0 && b.score == 0 && b.changeCost == 0 && hard.ConflictCount(hard.Check(b.s, nil)) == 0
}

func (b semesterBest) better(o semesterBest) bool {
	if o.s == nil {
		return true
	}
	if b.hardViolations != o.hardViolations {
		return b.hardViolations < o.hardViolations
	}
	if b.missing != o.missing {
		return b.missing < o.missing
	}
	if b.changeCost != o.changeCost {
		return b.changeCost < o.changeCost
	}
	if b.score != o.score {
		return b.score < o.score
	}
	if b.saturday != o.saturday {
		return b.saturday < o.saturday
	}
	return b.balance < o.balance
}

func evaluateSemester(a *semesterAttempt, tasks []compiler.Task, evaluator *soft.Evaluator, w soft.Weights, baseline []engine.Assignment, step int64) semesterBest {
	missing, _ := hard.MissingSemesterHours(a.s)
	b := semesterBest{s: a.s, hardViolations: hard.ConflictCount(hard.Check(a.s, nil)), missing: missing, score: evaluator.Full(a.s).Total(w), steps: step}
	if len(baseline) == len(a.s.P.Lessons) {
		b.changeCost = layered.Compare(a.s.P, baseline, a.s.Assignments()).Cost
	}
	if a.s.Semester.Config.RuleVersion >= constraints.Current {
		_, heavy := hard.Split(hard.Check(a.s, hard.Policy{hard.H7Completeness: hard.Off}))
		b.score += float64(len(heavy)*constraints.LessonOrderPenalty + soft.RoomDepartmentPenalty(a.s))
	}
	for _, task := range tasks {
		for _, l := range task.Lessons[:task.Count] {
			v := a.s.Assignment(l)
			if v.Placed && v.Slot.Day == domain.Saturday {
				pairs := v.Length() * bits.OnesCount64(v.Weeks)
				b.totalSaturday += pairs
				if task.Weekday && !task.Fixed {
					b.saturday += pairs
				}
			}
		}
	}
	for _, lessons := range a.groups {
		var periods [52][5]int
		for _, l := range lessons {
			v := a.s.Assignment(l)
			if v.Slot.Day >= domain.Saturday {
				continue
			}
			for _, week := range v.TeachingWeeks() {
				periods[week-1][v.Slot.Day] += v.Length()
			}
		}
		for _, week := range periods {
			for _, day := range week {
				b.balance += day * day
			}
		}
	}
	return b
}

func semesterWorker(ctx context.Context, p *engine.Problem, sem *engine.Semester, tasks []compiler.Task, opt Options, seed uint64, saturday bool, warm []engine.Assignment) semesterBest {
	rng := rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15))
	order := slices.Clone(tasks)
	weights := soft.DefaultWeights()
	if opt.Weights != nil {
		weights = *opt.Weights
	}
	var best semesterBest
	var attempts int64
	evaluator := soft.NewWithHistory(p, opt.HistoricalPreferences)
	preferStudyPeriod := sem.Config.ExactStudyPeriod && weights[soft.StudyPeriod] > 0
	var preferencesByTask []semesterSlotPriority
	if preferStudyPeriod {
		preferencesByTask = rankSemesterSlots(len(p.Lessons), tasks, evaluator, saturday)
	}
	hasParent := slices.ContainsFunc(opt.InitialAssignments, func(a engine.Assignment) bool { return a.Placed })
	for best.s == nil || ctx.Err() == nil && (opt.MaxSteps <= 0 || attempts < opt.MaxSteps) {
		// Preserve one exploratory full restart in four, including the old
		// random traversal of all candidates on that restart.
		guide := preferStudyPeriod && attempts%4 != 3
		a := newSemesterAttempt(p, sem)
		if weights[soft.HistoricalPreferences] > 0 {
			a.historicalRooms = opt.HistoricalPreferences
		}
		if preferStudyPeriod {
			for _, task := range tasks {
				if task.Fixed {
					a.choose(task, task.Options[0], nil)
				}
			}
			for l, assignment := range opt.InitialAssignments {
				if assignment.Pinned {
					a.inherit(int32(l), assignment)
				}
			}
		}
		if attempts == 0 {
			for l, assignment := range warm {
				if preferStudyPeriod {
					a.inherit(int32(l), assignment)
				} else if assignment.Placed {
					a.place(int32(l), assignment)
				}
			}
		}
		for l, assignment := range opt.InitialAssignments {
			a.inherit(int32(l), assignment)
		}
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		if guide {
			slices.SortStableFunc(order, func(x, y compiler.Task) int {
				return preferencesByTask[x.Lessons[0]].domainSize - preferencesByTask[y.Lessons[0]].domainSize
			})
		} else if attempts%4 != 3 {
			slices.SortStableFunc(order, func(x, y compiler.Task) int { return len(x.Options) - len(y.Options) })
		}
		slices.SortStableFunc(order, func(x, y compiler.Task) int {
			switch {
			case x.Fixed == y.Fixed:
				return 0
			case x.Fixed:
				return -1
			default:
				return 1
			}
		})
		for _, task := range order {
			if task.Fixed && !preferStudyPeriod {
				if a.s.Assignment(task.Lessons[0]).Placed {
					continue
				}
				a.choose(task, task.Options[0], rng)
			}
		}
		if best.s != nil && attempts%4 != 3 {
			// Keep most placements from the best solution and reinsert the rest as a batch.
			for _, task := range order {
				if task.Fixed || rng.IntN(5) == 0 || !best.s.Assignment(task.Lessons[0]).Placed ||
					preferStudyPeriod && a.s.Assignment(task.Lessons[0]).Placed {
					continue
				}
				for _, l := range task.Lessons[:task.Count] {
					a.place(l, best.s.Assignment(l))
				}
			}
		}
		for _, task := range order {
			if len(task.Options) == 0 || a.s.Assignment(task.Lessons[0]).Placed {
				continue
			}
			if ctx.Err() != nil && !task.Fixed {
				break
			}
			var priority semesterSlotPriority
			if guide {
				priority = preferencesByTask[task.Lessons[0]]
			}
			for i := range priority.traverse(len(task.Options), rng) {
				option := task.Options[i]
				if !saturday && !task.Fixed && task.Weekday && option.Assignments[0].Slot.Day == domain.Saturday {
					continue
				}
				if a.choose(task, option, rng) {
					break
				}
			}
		}
		// Fill every directly available slot before spending time moving parent
		// placements. Expensive repair of a single task must not starve later ones.
		if hasParent && ctx.Err() == nil {
			for _, task := range order {
				if ctx.Err() != nil {
					break
				}
				if len(task.Options) == 0 || task.Fixed || a.s.Assignment(task.Lessons[0]).Placed {
					continue
				}
				if slices.ContainsFunc(task.Lessons[:task.Count], func(l int32) bool { return int(l) < len(opt.InitialAssignments) && opt.InitialAssignments[l].Placed }) {
					continue
				}
				start := rng.IntN(len(task.Options))
				for i := range min(4, len(task.Options)) {
					if ctx.Err() != nil {
						break
					}
					option := task.Options[(start+i)%len(task.Options)]
					if !saturday && task.Weekday && option.Assignments[0].Slot.Day == domain.Saturday {
						continue
					}
					if repaired, ok := chooseWithLayerRepair(ctx, a, task, option, tasks, opt.InitialAssignments, saturday, rng); ok {
						a = repaired
						break
					}
				}
			}
		}
		attempts++
		b := evaluateSemester(a, tasks, evaluator, weights, opt.InitialAssignments, attempts)
		if b.better(best) {
			best = b
		}
		if (opt.StopWhenZero || opt.UntilStopped) && best.zero() {
			break
		}
	}
	best.steps = attempts
	return best
}

func diagnoseUnplaced(ctx context.Context, s *engine.Schedule, tasks []compiler.Task) map[domain.LessonID]string {
	attempt := newSemesterAttempt(s.P, s.Semester)
	for l, a := range s.Assignments() {
		if a.Placed && (a.Room != engine.None || !s.LessonRequiresRoom(int32(l))) {
			attempt.place(int32(l), a)
		}
	}
	diagnosis := map[domain.LessonID]string{}
	for _, task := range tasks {
		if s.Assignment(task.Lessons[0]).Placed {
			continue
		}
		var reason string
		if len(task.Options) == 0 {
			reason = "Ни один слот не проходит ограничения доступности преподавателя, кабинета и семестра"
			if task.Count == 2 {
				reason = "Для обеих подгрупп нет общего разрешённого слота"
			}
			for _, l := range task.Lessons[:task.Count] {
				if s.LessonRequiresRoom(l) && len(s.Semester.Plans[l].Rooms) == 0 {
					reason = "Нет аудитории нужного типа, вместимости или оборудования"
					break
				}
			}
		} else {
			var causes []string
			for _, option := range task.Options {
				if ctx.Err() != nil {
					reason = "Поиск завершился до размещения блока; подробная диагностика занятости ограничена по времени"
					break
				}
				_, why := attempt.selectRooms(task, option, nil)
				if why == "" {
					reason = "Поиск завершился до размещения блока. В текущем варианте есть допустимый слот"
					break
				}
				if !slices.Contains(causes, why) {
					causes = append(causes, why)
				}
			}
			if reason == "" {
				reason = "Допустимые слоты исключены по следующим причинам: " + strings.Join(causes, ", ")
			}
		}
		for _, l := range task.Lessons[:task.Count] {
			diagnosis[s.P.Lessons[l].ID] = reason
		}
	}
	return diagnosis
}

func solveSemester(ctx context.Context, p *engine.Problem, cfg engine.SemesterConfig, opt Options, report func(Progress)) (*Solved, error) {
	started := time.Now()
	if opt.UntilStopped {
		// One interval controls preview frequency, never the lifetime of the job.
		opt.Budget = 3 * time.Second
		opt.StopWhenZero = false
	} else if opt.Budget <= 0 {
		opt.Budget = time.Minute
	}
	if opt.Name == "" {
		opt.Name = "Рабочее расписание"
	}
	loadCtx := ctx
	if opt.Restore != nil {
		var cancel context.CancelFunc
		loadCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	compiled, err := compiler.Compile(loadCtx, p, cfg)
	if err != nil {
		return nil, err
	}
	sem, tasks := compiled.Semester, compiled.Tasks
	if len(tasks) == 0 {
		return nil, ErrEmptyCurriculum
	}
	sem.MoreDays = map[domain.TeacherID]bool{}
	for _, id := range cfg.PartTime {
		var teacherTasks []compiler.Task
		for _, task := range tasks {
			if p.HasTeacher(&p.Lessons[task.Lessons[0]], id) {
				teacherTasks = append(teacherTasks, task)
			}
		}
		sem.MoreDays[id] = needsMoreDays(loadCtx, teacherTasks)
	}
	fixed := newSemesterAttempt(p, sem)
	rng := rand.New(rand.NewPCG(0, 1))
	for _, task := range tasks {
		if task.Fixed && !fixed.choose(task, task.Options[0], rng) {
			return nil, fmt.Errorf("fixed event lesson %d conflicts with another fixed event", p.Lessons[task.Lessons[0]].ID)
		}
	}
	workers := resolveSemesterParallelism(opt)
	var totalSteps int64
	run := func(phase context.Context, saturday bool, warm []engine.Assignment) semesterBest {
		result := make([]chan semesterBest, workers)
		for i := range result {
			result[i] = make(chan semesterBest, 1)
			go func(i int) {
				result[i] <- semesterWorker(phase, p, sem, tasks, opt, opt.Seed+uint64(i), saturday, warm)
			}(i)
		}
		var best semesterBest
		for _, ch := range result {
			b := <-ch
			totalSteps += b.steps
			if b.better(best) {
				best = b
			}
		}
		return best
	}
	if report != nil {
		report(Progress{Stage: "feasibility", Percent: 5, Lessons: len(tasks)})
	}
	searchStarted := time.Now()
	if opt.semesterMetrics != nil {
		opt.semesterMetrics.prepare = searchStarted.Sub(started)
	}
	deadline := searchStarted.Add(opt.Budget)
	weekdaysEnd := searchStarted.Add(opt.Budget * 2 / 3)
	if opt.Restore != nil && !opt.UntilStopped {
		weekdaysEnd = weekdaysEnd.Add(-opt.Restore.Elapsed / 3)
	}
	batchEnd := func(limit time.Time) time.Time {
		if opt.recorder != nil && time.Until(limit) > 3*time.Second {
			return time.Now().Add(3 * time.Second)
		}
		return limit
	}
	var best semesterBest
	if opt.Restore != nil {
		saved := opt.Restore.Semester
		a := newSemesterAttempt(p, sem)
		for i, v := range saved.Best {
			if v.Placed {
				a.place(int32(i), v)
			}
		}
		best = evaluateSemester(a, tasks, soft.NewWithHistory(p, opt.HistoricalPreferences), *opt.Weights, opt.InitialAssignments, saved.Steps)
		totalSteps = saved.Steps
		opt.Seed = saved.NextSeed - uint64(workers)
	} else {
		weekday, cancel := context.WithDeadline(ctx, batchEnd(weekdaysEnd))
		best = run(weekday, false, nil)
		cancel()
	}
	for {
		if opt.recorder != nil && ctx.Err() == nil {
			opt.recorder.semester(best, opt.Seed+uint64(workers), totalSteps, workers)
		}
		if report != nil {
			_, active := hard.MissingSemesterHours(best.s)
			preview := &Preview{MissingDiagnostics: hard.ExplainMissingHours(best.s, opt.Layer, false), Days: int(p.Grid.Days), PeriodsPerDay: int(p.Grid.PeriodsPerDay), TeachingWeeks: cfg.Weeks,
				Placed: placedCount(best.s.Assignments()), SoftPenalty: best.score}
			for i, plan := range sem.Plans {
				if plan.Duration != 0 {
					preview.Lessons = append(preview.Lessons, DescribeScheduleLesson(best.s, int32(i)))
				}
			}
			preview.HardViolations = hard.ConflictCount(hard.Check(best.s, nil))
			report(Progress{Stage: "optimization", Percent: 66, Lessons: active, Placed: preview.Placed, HardViolations: preview.HardViolations, SoftPenalty: best.score, Steps: totalSteps, Elapsed: time.Since(started).String(), Preview: preview})
		}
		if ctx.Err() != nil {
			break
		}
		if opt.UntilStopped {
			if best.zero() {
				<-ctx.Done()
				break
			}
			deadline = time.Now().Add(opt.Budget)
		} else if !time.Now().Before(deadline) {
			break
		}
		// At batch boundaries the next PCG streams are determined by their seeds.
		if opt.recorder != nil || opt.UntilStopped {
			opt.Seed += uint64(workers)
		}
		weekdaysOnly := opt.recorder != nil && time.Now().Before(weekdaysEnd)
		limit := deadline
		if weekdaysOnly {
			limit = weekdaysEnd
		}
		next, stop := context.WithDeadline(ctx, batchEnd(limit))
		b := run(next, !weekdaysOnly && best.missing > 0, best.s.Assignments())
		stop()
		if b.better(best) {
			best = b
		}
		if !opt.UntilStopped && (opt.recorder == nil || opt.MaxSteps > 0 || opt.StopWhenZero && best.zero()) {
			break
		}
	}
	if opt.semesterMetrics != nil {
		opt.semesterMetrics.search = time.Since(searchStarted)
	}
	sch := best.s
	// Saving the best schedule must not wait for an unbounded secondary search over
	// every remaining candidate after the primary generation budget expires.
	diagnosisCtx, cancelDiagnosis := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	sch.MissingReasons = diagnoseUnplaced(diagnosisCtx, sch, tasks)
	cancelDiagnosis()
	reasonCounts := map[string]int{}
	for _, reason := range sch.MissingReasons {
		reasonCounts[reason]++
	}
	var verifyStart time.Time
	if opt.semesterMetrics != nil {
		verifyStart = time.Now()
	}
	violations, _ := hard.Split(hard.Check(sch, nil))
	missing, surplus, active := hard.SemesterWorkloadCoverage(sch)
	if opt.semesterMetrics != nil {
		opt.semesterMetrics.verify = time.Since(verifyStart)
	}
	warnings := slices.Clone(sch.Semester.Warnings)
	for _, series := range sch.Semester.Series {
		warnings = append(warnings, series.Warnings...)
	}
	slices.Sort(warnings)
	warnings = slices.Compact(warnings)
	res := Result{MissingDiagnostics: hard.ExplainMissingHours(sch, opt.Layer, true), Name: opt.Name, VUCDay: cfg.VUCDay, Lessons: active, Placed: placedCount(sch.Assignments()), HardViolations: hard.ConflictCount(violations),
		CalendarsConfirmed: sch.Semester.CalendarsConfirmed(p), SurplusHours: surplus, CourseTerms: sch.Semester.CourseTerms,
		SoftPenalty: best.score, Steps: totalSteps, Duration: time.Since(started).String(), Cancelled: ctx.Err() != nil,
		Violations: convertViolations(p, violations), Ready: sch.Semester.CalendarsConfirmed(p) && missing == 0 && len(violations) == 0 && !sch.Semester.ReviewRequired, MissingHours: missing, MissingReasonCounts: reasonCounts, Warnings: warnings, OptionalSaturdayPairs: best.saturday, SaturdayPairs: best.totalSaturday}
	w := soft.DefaultWeights()
	if opt.Weights != nil {
		w = *opt.Weights
	}
	res.Soft = SoftCriterias(p, sch, w, opt.HistoricalPreferences)
	return &Solved{Problem: p, Schedule: sch, Result: res}, nil
}

// VUCDayCandidate contains one same-budget, same-seed evaluation of a semester-wide VUC day.
// ProvenImpossible is set only when compilation proves a VUC lesson has no candidate slot;
// an incomplete search is reported as unknown through Feasible=false and ProvenImpossible=false.
type VUCDayCandidate struct {
	Day              string               `json:"day"`
	Feasible         bool                 `json:"feasible"`
	ProvenImpossible bool                 `json:"proven_impossible"`
	TimedOut         bool                 `json:"timed_out"`
	TeacherCapacity  []VUCTeacherCapacity `json:"teacher_capacity,omitempty"`
	Result           Result               `json:"result"`
}

// VUCTeacherCapacity compares required and available teaching periods for an instructor under a candidate VUC day.
type VUCTeacherCapacity struct {
	TeacherID      int64  `json:"teacher_id"`
	Teacher        string `json:"teacher"`
	RequiredPairs  int    `json:"required_pairs"`
	AvailablePairs int    `json:"available_pairs"`
	Deficit        int    `json:"deficit"`
}

// VUCDayComparison records both Monday and Thursday evaluations and the selected VUC day.
type VUCDayComparison struct {
	Selected string          `json:"selected,omitempty"`
	Monday   VUCDayCandidate `json:"monday"`
	Thursday VUCDayCandidate `json:"thursday"`
}

// CompareVUCDays evaluates Monday and Thursday over the complete Problem with identical
// generation options. A tie deliberately selects Monday.
func CompareVUCDays(ctx context.Context, p *engine.Problem, cfg engine.SemesterConfig, opt Options) (VUCDayComparison, error) {
	comparison := VUCDayComparison{}
	if !slices.ContainsFunc(p.Lessons, func(lesson engine.Lesson) bool {
		return isVUCLessonName(p.Disciplines[lesson.Discipline].Name)
	}) {
		return comparison, errors.New("curriculum has no Основы военной подготовки lessons")
	}
	choices := []struct {
		day string
		out *VUCDayCandidate
	}{{"MO", &comparison.Monday}, {"TH", &comparison.Thursday}}
	for _, choice := range choices {
		candidateCfg := cfg
		candidateCfg.VUCDay = choice.day
		compiled, err := compiler.Compile(ctx, p, candidateCfg)
		if err != nil {
			return comparison, err
		}
		choice.out.Day = choice.day
		choice.out.TeacherCapacity = vucTeacherCapacity(p, compiled, candidateCfg)
		choice.out.ProvenImpossible = slices.ContainsFunc(choice.out.TeacherCapacity, func(c VUCTeacherCapacity) bool { return c.Deficit > 0 })
		for _, id := range compiled.EmptyDomains {
			index, ok := p.LessonIndex(id)
			if ok && isVUCLessonName(p.Disciplines[p.Lessons[index].Discipline].Name) {
				choice.out.ProvenImpossible = true
				break
			}
		}
		if choice.out.ProvenImpossible {
			continue
		}
		candidateOpt := opt
		candidateOpt.recorder, candidateOpt.Restore, candidateOpt.Resume = nil, nil, nil
		solved, err := solveSemester(ctx, p, candidateCfg, candidateOpt, nil)
		if err != nil {
			return comparison, err
		}
		choice.out.Result = solved.Result
		choice.out.Feasible = solved.Result.Ready && !solved.Result.Cancelled
		choice.out.TimedOut = !choice.out.Feasible && !choice.out.ProvenImpossible && !solved.Result.Cancelled
	}
	switch {
	case comparison.Monday.Feasible && comparison.Thursday.Feasible:
		if betterVUCCandidate(comparison.Thursday, comparison.Monday) {
			comparison.Selected = "TH"
		} else {
			comparison.Selected = "MO"
		}
	case comparison.Monday.Feasible:
		comparison.Selected = "MO"
	case comparison.Thursday.Feasible:
		comparison.Selected = "TH"
	}
	return comparison, nil
}

func vucTeacherCapacity(p *engine.Problem, compiled *compiler.CompiledProblem, cfg engine.SemesterConfig) []VUCTeacherCapacity {
	type slotKey struct{ week, period int }
	required := make([]int, len(p.Teachers))
	available := make([]map[slotKey]struct{}, len(p.Teachers))
	for i := range available {
		available[i] = map[slotKey]struct{}{}
	}
	for i, plan := range compiled.Semester.Plans {
		lesson := &p.Lessons[i]
		if !isVUCLessonName(p.Disciplines[lesson.Discipline].Name) {
			continue
		}
		for _, recurrence := range plan.Recurrence {
			count := bits.OnesCount64(recurrence.Weeks)
			for _, teacher := range lesson.Teachers {
				required[teacher] += count
			}
		}
	}
	for _, task := range compiled.Tasks {
		for _, option := range task.Options {
			for i, lessonIndex := range task.Lessons[:task.Count] {
				lesson := &p.Lessons[lessonIndex]
				if !isVUCLessonName(p.Disciplines[lesson.Discipline].Name) {
					continue
				}
				a := option.Assignments[i]
				if a.Slot.Day.String() != cfg.VUCDay {
					continue
				}
				for week := 1; week <= 52; week++ {
					if a.Weeks&(uint64(1)<<(week-1)) == 0 {
						continue
					}
					for offset := range a.Length() {
						cell := slotKey{week: week, period: int(a.Slot.Period) + offset}
						for _, teacher := range lesson.Teachers {
							available[teacher][cell] = struct{}{}
						}
					}
				}
			}
		}
	}
	var out []VUCTeacherCapacity
	for i, need := range required {
		if need == 0 {
			continue
		}
		capacity := len(available[i])
		out = append(out, VUCTeacherCapacity{TeacherID: int64(p.Teachers[i].ID), Teacher: p.Teachers[i].Name,
			RequiredPairs: need, AvailablePairs: capacity, Deficit: max(0, need-capacity)})
	}
	return out
}

func betterVUCCandidate(a, b VUCDayCandidate) bool {
	if a.Result.HardViolations != b.Result.HardViolations {
		return a.Result.HardViolations < b.Result.HardViolations
	}
	if a.Result.Placed != b.Result.Placed {
		return a.Result.Placed > b.Result.Placed
	}
	return a.Result.SoftPenalty < b.Result.SoftPenalty
}

func isVUCLessonName(name string) bool {
	return domain.IsVUCDiscipline(name)
}
