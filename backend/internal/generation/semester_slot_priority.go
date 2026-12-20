package generation

import (
	"cmp"
	"iter"
	"math/bits"
	"math/rand/v2"
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/compiler"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
)

// Ranking changes the order, not the legal set. The hard compiler still
// decides which times (including each actual VUC or teacher week) are possible.
type semesterSlotPriority struct {
	domainSize int
	ordered    []rankedSemesterSlot
}

type rankedSemesterSlot struct{ index, cost int }

func rankSemesterSlots(lessons int, tasks []compiler.Task, evaluator *soft.Evaluator, saturday bool) []semesterSlotPriority {
	priorities := make([]semesterSlotPriority, lessons)
	for _, task := range tasks {
		priority := &priorities[task.Lessons[0]]
		priority.domainSize = len(task.Options)
		if task.Fixed || len(task.Options) < 2 {
			continue
		}
		var penalties [2][]int
		for i, lesson := range task.Lessons[:task.Count] {
			penalties[i] = evaluator.ConstructionStudyPeriodPenalties(lesson)
		}
		ranked := make([]rankedSemesterSlot, len(task.Options))
		different := false
		for j, option := range task.Options {
			if !saturday && task.Weekday && option.Assignments[0].Slot.Day == domain.Saturday {
				priority.domainSize--
			}
			cost := 0
			for i, assignment := range option.Assignments[:task.Count] {
				first := int(assignment.Slot.Period)
				for period := first; period < first+assignment.Length(); period++ {
					cost += bits.OnesCount64(assignment.Weeks) * penalties[i][period]
				}
			}
			ranked[j] = rankedSemesterSlot{index: j, cost: cost}
			different = different || cost != ranked[0].cost
		}
		if different {
			slices.SortStableFunc(ranked, func(a, b rankedSemesterSlot) int { return cmp.Compare(a.cost, b.cost) })
			priority.ordered = ranked
		}
	}
	return priorities
}

// Traverse every option once: equal-cost bands use a seeded cyclic start; no
// bands means the original full random traversal (unknown or disabled preference).
func (p semesterSlotPriority) traverse(n int, rng *rand.Rand) iter.Seq[int] {
	return func(yield func(int) bool) {
		if n == 0 {
			return
		}
		if len(p.ordered) == 0 {
			start := rng.IntN(n)
			for i := range n {
				if !yield((start + i) % n) {
					return
				}
			}
			return
		}
		for left := 0; left < len(p.ordered); {
			right := left + 1
			for right < len(p.ordered) && p.ordered[right].cost == p.ordered[left].cost {
				right++
			}
			size := right - left
			start := rng.IntN(size)
			for i := range size {
				if !yield(p.ordered[left+(start+i)%size].index) {
					return
				}
			}
			left = right
		}
	}
}
