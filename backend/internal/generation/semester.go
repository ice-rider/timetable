package generation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
)

type semesterSlot struct {
	assignments [2]engine.Assignment
	rooms       [2][]int32
}

type semesterTask struct {
	lessons [2]int32
	n       int
	options []semesterSlot
	weekday bool
	fixed   bool
}

func readSemester(path string) (engine.SemesterConfig, error) {
	var cfg engine.SemesterConfig
	f, err := os.Open(path)
	if err != nil {
		return cfg, fmt.Errorf("open local semester configuration: %w", err)
	}
	defer f.Close()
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

func semesterTasks(ctx context.Context, s *engine.Schedule) ([]semesterTask, error) {
	var tasks []semesterTask
	for i, plan := range s.Semester.Plans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if plan.Duration == 0 {
			continue
		}
		task := semesterTask{lessons: [2]int32{int32(i), engine.None}, n: 1, fixed: plan.Fixed != nil}
		var partner engine.LessonPlan
		if plan.Partner != 0 {
			j, _ := s.P.LessonIndex(plan.Partner)
			if int(j) < i {
				continue
			}
			task.lessons[1], task.n = j, 2
			partner = s.Semester.Plans[j]
		}
		for _, slot := range s.P.Grid.Slots() {
			if slot.Day > domain.Saturday && !task.fixed {
				continue
			}
			if task.fixed && (slot.Day != plan.Fixed.Slot.Day || slot.Period != plan.Fixed.Slot.Period) {
				continue
			}
			for _, r := range plan.Recurrence {
				a := plan.Assignment(slot, engine.None, r)
				var fixedRoom *int32
				if task.fixed {
					a = *plan.Fixed
					fixedRoom = &plan.Fixed.Room
				}
				rooms := eligibleRooms(s, int32(i), a, fixedRoom)
				if len(rooms) == 0 {
					continue
				}
				opt := semesterSlot{assignments: [2]engine.Assignment{a, {}}, rooms: [2][]int32{rooms, nil}}
				if task.n == 1 {
					task.options = append(task.options, opt)
				}
				if task.n == 2 {
					for _, r2 := range partner.Recurrence {
						b := partner.Assignment(slot, engine.None, r2)
						if a.Weeks&b.Weeks != 0 {
							continue
						}
						rooms2 := eligibleRooms(s, task.lessons[1], b, nil)
						if len(rooms2) == 0 {
							continue
						}
						opt.assignments[1], opt.rooms[1] = b, rooms2
						task.options = append(task.options, opt)
					}
				}
			}
		}
		task.weekday = slices.ContainsFunc(task.options, func(o semesterSlot) bool { return o.assignments[0].Slot.Day < domain.Saturday })
		if task.fixed && len(task.options) == 0 {
			return nil, fmt.Errorf("fixed event lesson %d has no valid slot or room", s.P.Lessons[i].ID)
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func eligibleRooms(s *engine.Schedule, l int32, a engine.Assignment, fixed *int32) []int32 {
	plan := s.Semester.Plans[l]
	if s.CanSet(l, a) != nil {
		return nil
	}
	cells := a.AvailabilityCells(s.P.Grid)
	for _, cell := range cells {
		if s.P.TeamUnavailable(&s.P.Lessons[l], cell) {
			return nil
		}
	}
	if !s.P.Lessons[l].RequiresRoom() {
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

// Four-day feasibility is checked using each teacher's own permitted blocks.
// A truncated search leaves the limit in force.
func needsMoreDays(ctx context.Context, tasks []semesterTask) bool {
	if len(tasks) <= 4 || slices.ContainsFunc(tasks, func(t semesterTask) bool { return len(t.options) == 0 }) {
		return false
	}
	slices.SortStableFunc(tasks, func(a, b semesterTask) int { return len(a.options) - len(b.options) })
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
		for _, option := range task.options {
			attempts++
			day := option.assignments[0].Slot.Day
			next := days | 1<<day
			if bits.OnesCount8(next) > 4 {
				continue
			}
			conflict := false
			for _, a := range option.assignments[:task.n] {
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
			for _, a := range option.assignments[:task.n] {
				for k := range a.Length() {
					occupied[day][int(a.Slot.Period)+k] |= a.Weeks
				}
			}
			if fits(i+1, next) {
				return true
			}
			for _, a := range option.assignments[:task.n] {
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
	s            *engine.Schedule
	teachers     [][]int32
	groups       [][]int32
	rooms        [][]int32
	lessonGroups [][]int32
}

func newSemesterAttempt(p *engine.Problem, sem *engine.Semester) *semesterAttempt {
	s := engine.NewSchedule(p)
	s.Semester = sem
	a := &semesterAttempt{s: s, teachers: make([][]int32, len(p.Teachers)), groups: make([][]int32, len(p.Groups)), rooms: make([][]int32, len(p.Rooms)), lessonGroups: make([][]int32, len(p.Lessons))}
	for i, l := range p.Lessons {
		for _, u := range l.Units {
			g := p.Units[u].Group
			if !slices.Contains(a.lessonGroups[i], g) {
				a.lessonGroups[i] = append(a.lessonGroups[i], g)
			}
		}
	}
	return a
}

func (a *semesterAttempt) place(l int32, v engine.Assignment) {
	_ = a.s.Set(l, v)
	for _, t := range a.s.P.Lessons[l].Teachers {
		a.teachers[t] = append(a.teachers[t], l)
	}
	if v.Room != engine.None {
		a.rooms[v.Room] = append(a.rooms[v.Room], l)
	}
	for _, g := range a.lessonGroups[l] {
		a.groups[g] = append(a.groups[g], l)
	}
}

func (a *semesterAttempt) placementIssue(l int32, v engine.Assignment) string {
	s, p := a.s, a.s.P
	for _, teacher := range p.Lessons[l].Teachers {
		days := uint8(1 << v.Slot.Day)
		for _, o := range a.teachers[teacher] {
			b := s.Assignment(o)
			if b.Overlaps(v) {
				return "накладка преподавателя"
			}
			days |= 1 << b.Slot.Day
		}
		t := p.Teachers[teacher].ID
		if bits.OnesCount8(days) > 4 && slices.Contains(s.Semester.Config.PartTime, t) && !s.Semester.MoreDays[t] {
			return "более четырёх рабочих дней у совместителя"
		}
	}
	for _, g := range a.lessonGroups[l] {
		var sameDay []int32
		for _, o := range a.groups[g] {
			if !sharesStudents(p, l, o, g) {
				continue
			}
			b := s.Assignment(o)
			if b.Overlaps(v) {
				return "накладка учащихся"
			}
			if hard.BadOrder(s, l, v, o, b) {
				return "порядок лекций, практик и лабораторных"
			}
			if b.Slot.Day == v.Slot.Day && b.Weeks&v.Weeks != 0 {
				sameDay = append(sameDay, o)
			}
		}
		if len(hard.DailyLimit(s, l, v, g, sameDay)) != 0 {
			return "дневной лимит пар у учащихся"
		}
	}
	return ""
}

func sharesStudents(p *engine.Problem, l, o, g int32) bool {
	for _, u := range p.Lessons[l].Units {
		x := p.Units[u]
		if x.Group != g {
			continue
		}
		for _, v := range p.Lessons[o].Units {
			y := p.Units[v]
			if y.Group == g && (x.Division == engine.None || y.Division == engine.None || x.Division != y.Division || x.Part == y.Part) {
				return true
			}
		}
	}
	return false
}

func (a *semesterAttempt) selectRooms(task semesterTask, slot semesterSlot, rng *rand.Rand) ([2]engine.Assignment, string) {
	chosen := slot.assignments
	for i, l := range task.lessons[:task.n] {
		if reason := a.placementIssue(l, chosen[i]); reason != "" {
			return chosen, reason
		}
		if !a.s.P.Lessons[l].RequiresRoom() {
			chosen[i].Room = engine.None
			continue
		}
		rooms := slot.rooms[i]
		start := 0
		if rng != nil {
			start = rng.IntN(len(rooms))
		}
		chosen[i].Room = engine.None
		for j := range rooms {
			r := rooms[(start+j)%len(rooms)]
			if !slices.ContainsFunc(a.rooms[r], func(o int32) bool { return a.s.Assignment(o).Overlaps(chosen[i]) }) {
				chosen[i].Room = r
				break
			}
		}
		if chosen[i].Room == engine.None {
			return chosen, "занята подходящая аудитория"
		}
	}
	return chosen, ""
}

func (a *semesterAttempt) choose(task semesterTask, slot semesterSlot, rng *rand.Rand) bool {
	chosen, reason := a.selectRooms(task, slot, rng)
	if reason != "" {
		return false
	}
	for i, l := range task.lessons[:task.n] {
		a.place(l, chosen[i])
	}
	return true
}

type semesterBest struct {
	s                                *engine.Schedule
	missing, saturday, totalSaturday int
	score                            float64
	balance                          int
	steps                            int64
}

func (b semesterBest) zero() bool {
	return b.missing == 0 && b.saturday == 0 && b.score == 0 && hard.ConflictCount(hard.Check(b.s, nil)) == 0
}

func (b semesterBest) better(o semesterBest) bool {
	if o.s == nil {
		return true
	}
	if b.missing != o.missing {
		return b.missing < o.missing
	}
	if b.saturday != o.saturday {
		return b.saturday < o.saturday
	}
	if b.score != o.score {
		return b.score < o.score
	}
	return b.balance < o.balance
}

func evaluateSemester(a *semesterAttempt, tasks []semesterTask, evaluator *soft.Evaluator, w soft.Weights, step int64) semesterBest {
	missing, _ := hard.MissingSemesterHours(a.s)
	b := semesterBest{s: a.s, missing: missing, score: evaluator.Full(a.s).Total(w), steps: step}
	for _, task := range tasks {
		for _, l := range task.lessons[:task.n] {
			v := a.s.Assignment(l)
			if v.Placed && v.Slot.Day == domain.Saturday {
				pairs := v.Length() * bits.OnesCount64(v.Weeks)
				b.totalSaturday += pairs
				if task.weekday && !task.fixed {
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

func semesterWorker(ctx context.Context, p *engine.Problem, sem *engine.Semester, tasks []semesterTask, opt Options, seed uint64, saturday bool) semesterBest {
	rng := rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15))
	order := slices.Clone(tasks)
	weights := soft.DefaultWeights()
	if opt.Weights != nil {
		weights = *opt.Weights
	}
	var best semesterBest
	var attempts int64
	evaluator := soft.New(p)
	for best.s == nil || ctx.Err() == nil && (opt.MaxSteps <= 0 || attempts < opt.MaxSteps) {
		a := newSemesterAttempt(p, sem)
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		if attempts%4 != 3 {
			slices.SortStableFunc(order, func(x, y semesterTask) int { return len(x.options) - len(y.options) })
		}
		slices.SortStableFunc(order, func(x, y semesterTask) int {
			switch {
			case x.fixed == y.fixed:
				return 0
			case x.fixed:
				return -1
			default:
				return 1
			}
		})
		for _, task := range order {
			if task.fixed {
				a.choose(task, task.options[0], rng)
			}
		}
		if best.s != nil && attempts%4 != 3 {
			// Keep most placements from the best solution and reinsert the rest as a batch.
			for _, task := range order {
				if task.fixed || rng.IntN(5) == 0 || !best.s.Assignment(task.lessons[0]).Placed {
					continue
				}
				for _, l := range task.lessons[:task.n] {
					a.place(l, best.s.Assignment(l))
				}
			}
		}
		for _, task := range order {
			if len(task.options) == 0 || a.s.Assignment(task.lessons[0]).Placed {
				continue
			}
			if ctx.Err() != nil && !task.fixed {
				break
			}
			start := rng.IntN(len(task.options))
			for i := range task.options {
				option := task.options[(start+i)%len(task.options)]
				if !saturday && !task.fixed && task.weekday && option.assignments[0].Slot.Day == domain.Saturday {
					continue
				}
				if a.choose(task, option, rng) {
					break
				}
			}
		}
		attempts++
		b := evaluateSemester(a, tasks, evaluator, weights, attempts)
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

func diagnoseUnplaced(s *engine.Schedule, tasks []semesterTask) map[domain.LessonID]string {
	attempt := newSemesterAttempt(s.P, s.Semester)
	for l, a := range s.Assignments() {
		if a.Placed && (a.Room != engine.None || !s.P.Lessons[l].RequiresRoom()) {
			attempt.place(int32(l), a)
		}
	}
	diagnosis := map[domain.LessonID]string{}
	for _, task := range tasks {
		if s.Assignment(task.lessons[0]).Placed {
			continue
		}
		var reason string
		if len(task.options) == 0 {
			reason = "Ни один слот не проходит ограничения доступности преподавателя, кабинета и семестра"
			if task.n == 2 {
				reason = "Для обеих подгрупп нет общего разрешённого слота"
			}
			for _, l := range task.lessons[:task.n] {
				if s.P.Lessons[l].RequiresRoom() && len(s.Semester.Plans[l].Rooms) == 0 {
					reason = "Нет аудитории нужного типа, вместимости или оборудования"
					break
				}
			}
		} else {
			var causes []string
			for _, option := range task.options {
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
		for _, l := range task.lessons[:task.n] {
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
	sem, err := engine.BuildSemester(p, cfg)
	if err != nil {
		return nil, err
	}
	empty := engine.NewSchedule(p)
	empty.Semester = sem
	loadCtx := ctx
	if opt.Restore != nil {
		var cancel context.CancelFunc
		loadCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	tasks, err := semesterTasks(loadCtx, empty)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, ErrEmptyCurriculum
	}
	sem.MoreDays = map[domain.TeacherID]bool{}
	for _, id := range cfg.PartTime {
		var teacherTasks []semesterTask
		for _, task := range tasks {
			if p.HasTeacher(&p.Lessons[task.lessons[0]], id) {
				teacherTasks = append(teacherTasks, task)
			}
		}
		sem.MoreDays[id] = needsMoreDays(loadCtx, teacherTasks)
	}
	fixed := newSemesterAttempt(p, sem)
	rng := rand.New(rand.NewPCG(0, 1))
	for _, task := range tasks {
		if task.fixed && !fixed.choose(task, task.options[0], rng) {
			return nil, fmt.Errorf("fixed event lesson %d conflicts with another fixed event", p.Lessons[task.lessons[0]].ID)
		}
	}
	workers := resolveParallelism(opt.Parallelism)
	var totalSteps int64
	run := func(phase context.Context, saturday bool) semesterBest {
		result := make([]chan semesterBest, workers)
		for i := range result {
			result[i] = make(chan semesterBest, 1)
			go func(i int) { result[i] <- semesterWorker(phase, p, sem, tasks, opt, opt.Seed+uint64(i), saturday) }(i)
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
		best = evaluateSemester(a, tasks, soft.New(p), *opt.Weights, saved.Steps)
		totalSteps = saved.Steps
		opt.Seed = saved.NextSeed - uint64(workers)
	} else {
		weekday, cancel := context.WithDeadline(ctx, batchEnd(weekdaysEnd))
		best = run(weekday, false)
		cancel()
	}
	for {
		if opt.recorder != nil && ctx.Err() == nil {
			opt.recorder.semester(best, opt.Seed+uint64(workers), totalSteps, workers)
		}
		if report != nil {
			_, active := hard.MissingSemesterHours(best.s)
			preview := &Preview{Days: int(p.Grid.Days), PeriodsPerDay: int(p.Grid.PeriodsPerDay), TeachingWeeks: cfg.Weeks,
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
		b := run(next, !weekdaysOnly && best.missing > 0)
		stop()
		if b.better(best) {
			best = b
		}
		if !opt.UntilStopped && (opt.recorder == nil || opt.MaxSteps > 0 || opt.StopWhenZero && best.zero()) {
			break
		}
	}
	sch := best.s
	sch.MissingReasons = diagnoseUnplaced(sch, tasks)
	reasonCounts := map[string]int{}
	for _, reason := range sch.MissingReasons {
		reasonCounts[reason]++
	}
	violations, _ := hard.Split(hard.Check(sch, nil))
	missing, active := hard.MissingSemesterHours(sch)
	res := Result{Name: opt.Name, Lessons: active, Placed: placedCount(sch.Assignments()), HardViolations: hard.ConflictCount(violations),
		SoftPenalty: best.score, Steps: totalSteps, Duration: time.Since(started).String(), Cancelled: ctx.Err() != nil,
		Violations: convertViolations(p, violations), Ready: missing == 0 && len(violations) == 0, MissingHours: missing, MissingReasonCounts: reasonCounts, OptionalSaturdayPairs: best.saturday, SaturdayPairs: best.totalSaturday}
	w := soft.DefaultWeights()
	if opt.Weights != nil {
		w = *opt.Weights
	}
	res.Soft = SoftCriterias(p, sch, w)
	return &Solved{Problem: p, Schedule: sch, Result: res}, nil
}
