package layered

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestCompareLayerChanges(t *testing.T) {
	p := &engine.Problem{
		Lessons: []engine.Lesson{{}},
		Rooms: []engine.Room{
			{Building: 0}, {Building: 0}, {Building: 1},
		},
	}
	base := []engine.Assignment{{Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: 2}, Room: 0, Duration: 1}}

	t.Run("unchanged assignment has no marginal change", func(t *testing.T) {
		got := Compare(p, base, append([]engine.Assignment(nil), base...))
		if got.ChangedLessons != 0 || got.ChangedWeeks != 0 || got.Cost != 0 {
			t.Fatalf("unchanged comparison = %+v", got)
		}
	})

	t.Run("single day and cross-building room move is counted once", func(t *testing.T) {
		next := []engine.Assignment{{Placed: true, Slot: domain.Slot{Day: domain.Tuesday, Period: 2}, Room: 2, Duration: 1}}
		got := Compare(p, base, next)
		if got.ChangedLessons != 1 || got.ChangedWeeks != 1 || got.RoomChanges != 1 || got.TimeChanges != 1 || got.Cost != 23 {
			t.Fatalf("single move comparison = %+v, want one change costing 23", got)
		}
	})

	t.Run("same-building room swap costs less than cross-building swap", func(t *testing.T) {
		sameBuilding := base[0]
		sameBuilding.Room = 1
		crossBuilding := base[0]
		crossBuilding.Room = 2
		if got := ChangeCost(p, 0, base[0], sameBuilding); got != 1 {
			t.Fatalf("same-building room change cost=%v, want 1", got)
		}
		if got := ChangeCost(p, 0, base[0], crossBuilding); got != 3 {
			t.Fatalf("cross-building room change cost=%v, want 3", got)
		}
	})
}
