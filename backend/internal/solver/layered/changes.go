// Package layered measures and scores changes from an earlier layer without
// restricting the candidate domain. Hard rules and pinned assignments remain
// the optimizer's authority.
package layered

import (
	"math/bits"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// PolicyVersion identifies the cost rules included in generation checkpoints.
const PolicyVersion = "layer-change-cost-v1"

const (
	roomSameBuildingCost  = 1.0
	roomOtherBuildingCost = 3.0
	adjacentPeriodCost    = 5.0
	fartherPeriodCost     = 10.0
	dayCost               = 20.0
	weekCost              = 25.0
)

// Difference summarizes changes in already placed lessons. ChangedWeeks counts
// actual teaching weeks when assignments carry week masks; parity-only schedules
// count one changed cycle occurrence rather than expanding a series to a semester.
type Difference struct {
	ChangedLessons int     `json:"changed_lessons"`
	ChangedWeeks   int     `json:"changed_weeks"`
	RoomChanges    int     `json:"room_changes"`
	TimeChanges    int     `json:"time_changes"`
	Cost           float64 `json:"cost"`
	WeekBasis      string  `json:"week_basis"`
}

// ChangeCost scores a candidate assignment against its prior-layer placement.
// New lessons without a prior placement have no change cost. Removing previously
// placed teaching is charged by the same weekly cost used for a changed week.
func ChangeCost(p *engine.Problem, lesson int32, before, after engine.Assignment) float64 {
	if !before.Placed {
		return 0
	}
	if !after.Placed {
		return weekCost * float64(weekUnits(before))
	}
	if before.Weeks == 0 && after.Weeks == 0 {
		if samePlacement(before, after) {
			return 0
		}
		return movementCost(p, lesson, before, after)
	}

	beforeWeeks, afterWeeks := before.WeekMask(), after.WeekMask()
	commonWeeks := bits.OnesCount64(beforeWeeks & afterWeeks)
	changedWeekSet := bits.OnesCount64(beforeWeeks ^ afterWeeks)
	cost := weekCost * float64(changedWeekSet)
	if !samePlacement(before, after) {
		cost += movementCost(p, lesson, before, after) * float64(commonWeeks)
	}
	return cost
}

// Compare returns the actual assignment difference from a baseline. Baseline
// entries without a placed assignment represent newly introduced lessons and
// are intentionally omitted from the change count.
func Compare(p *engine.Problem, baseline, current []engine.Assignment) Difference {
	out := Difference{WeekBasis: "cycle_slots"}
	if p == nil {
		return out
	}
	limit := min(len(p.Lessons), min(len(baseline), len(current)))
	for i := 0; i < limit; i++ {
		before, after := baseline[i], current[i]
		if !before.Placed {
			continue
		}
		if before.Weeks != 0 || after.Weeks != 0 {
			out.WeekBasis = "teaching_weeks"
		}
		changed, changedWeeks, roomChanges, timeChanges := assignmentDifference(before, after)
		if !changed {
			continue
		}
		out.ChangedLessons++
		out.ChangedWeeks += changedWeeks
		out.RoomChanges += roomChanges
		out.TimeChanges += timeChanges
		out.Cost += ChangeCost(p, int32(i), before, after)
	}
	return out
}

func assignmentDifference(before, after engine.Assignment) (changed bool, weeks, rooms, times int) {
	if !before.Placed {
		return false, 0, 0, 0
	}
	if !after.Placed {
		return true, weekUnits(before), 0, weekUnits(before)
	}
	if before.Weeks == 0 && after.Weeks == 0 {
		if samePlacement(before, after) {
			return false, 0, 0, 0
		}
		weeks = 1
		if before.Room != after.Room {
			rooms = 1
		}
		if before.Slot != after.Slot {
			times = 1
		}
		return true, weeks, rooms, times
	}

	beforeWeeks, afterWeeks := before.WeekMask(), after.WeekMask()
	setChanges := bits.OnesCount64(beforeWeeks ^ afterWeeks)
	common := bits.OnesCount64(beforeWeeks & afterWeeks)
	if samePlacement(before, after) && setChanges == 0 {
		return false, 0, 0, 0
	}
	weeks = setChanges
	if !samePlacement(before, after) {
		weeks += common
		if before.Room != after.Room {
			rooms = common
		}
		if before.Slot != after.Slot {
			times = common
		}
	}
	return weeks > 0 || !samePlacement(before, after), weeks, rooms, times
}

func weekUnits(a engine.Assignment) int {
	if a.Weeks != 0 {
		return bits.OnesCount64(a.Weeks)
	}
	return 1
}

func samePlacement(a, b engine.Assignment) bool {
	return a.Placed == b.Placed && (!a.Placed || a.Slot == b.Slot && a.Room == b.Room && a.Duration == b.Duration)
}

func movementCost(p *engine.Problem, lesson int32, before, after engine.Assignment) float64 {
	cost := 0.0
	if before.Slot.Day != after.Slot.Day {
		cost += dayCost
	} else if before.Slot.Period != after.Slot.Period {
		distance := int(before.Slot.Period) - int(after.Slot.Period)
		if distance < 0 {
			distance = -distance
		}
		if distance == 1 {
			cost += adjacentPeriodCost
		} else {
			cost += fartherPeriodCost
		}
	} else if before.Slot.Parity != after.Slot.Parity {
		cost += weekCost
	}
	if before.Room != after.Room {
		if sameBuilding(p, before.Room, after.Room) {
			cost += roomSameBuildingCost
		} else {
			cost += roomOtherBuildingCost
		}
	}
	if before.Duration != after.Duration {
		cost += weekCost
	}
	return cost
}

func sameBuilding(p *engine.Problem, before, after int32) bool {
	if p == nil || before < 0 || after < 0 || int(before) >= len(p.Rooms) || int(after) >= len(p.Rooms) {
		return false
	}
	return p.Rooms[before].Building == p.Rooms[after].Building
}
