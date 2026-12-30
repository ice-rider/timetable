package soft

import (
	"slices"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// RoomDepartmentRank uses confirmed assignments only. Lower values are preferred.
func RoomDepartmentRank(lesson engine.Lesson, room engine.Room) int {
	if lesson.DepartmentKey == "" || slices.Contains(room.DepartmentKeys, lesson.DepartmentKey) {
		return 0
	}
	if room.Shared {
		return 1
	}
	if len(room.DepartmentKeys) == 0 {
		return 2
	}
	return 3
}

// RoomDepartmentPenalty sums departmental room-preference costs across placed lessons with assigned rooms.
func RoomDepartmentPenalty(s *engine.Schedule) int {
	var total int
	for i, lesson := range s.P.Lessons {
		a := s.Assignment(int32(i))
		if a.Placed && a.Room != engine.None {
			switch RoomDepartmentRank(lesson, s.P.Rooms[a.Room]) {
			case 1:
				total += 2
			case 2:
				total += 5
			case 3:
				total += 30
			}
		}
	}
	return total
}
