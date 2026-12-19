package generation

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
)

func TestHistoricalRoomConsensusIsNarrowAndRoomOnly(t *testing.T) {
	p := &engine.Problem{
		Rooms: []engine.Room{{Name: "M-101"}, {Name: "M-102"}},
		Lessons: []engine.Lesson{
			{ID: 1, Item: 101, Discipline: 7, Kind: "lecture", RoomType: "lecture", DepartmentKey: "math"},
			{ID: 2, Item: 102, Discipline: 7, Kind: "lecture", RoomType: "lecture", DepartmentKey: "math"},
			{ID: 3, Item: 103, Discipline: 7, Kind: "lecture", RoomType: "lecture", DepartmentKey: "math"},
			{ID: 4, Item: 104, Discipline: 7, Kind: "lab", RoomType: "laboratory", DepartmentKey: "math"},
			{ID: 5, Item: 105, Discipline: 7, Kind: "lecture", RoomType: "lecture"},
		},
	}
	first := preferences.Observation{ActivityID: "1", Day: domain.Monday, Period: 1, Room: "M-101"}
	second := preferences.Observation{ActivityID: "2", Day: domain.Tuesday, Period: 2, Room: "m-101"}
	history := preferences.Aggregate([]preferences.Observation{first, second})
	addCorroboratedHistoricalRooms(p, history)
	if data := history["3"]; preferences.RoomFrequency(data, "M-101") != 1 || len(data.Days) != 0 || len(data.Periods) != 0 || data.Count != 1 || !data.InferredRoom {
		t.Fatalf("wrong room-only fallback: %+v", data)
	}
	if _, has := history["4"]; has {
		t.Fatal("different type inherited a room")
	}
	if _, has := history["5"]; has {
		t.Fatal("unknown department inherited a room")
	}
	second.Room = "M-102"
	history = preferences.Aggregate([]preferences.Observation{first, second})
	addCorroboratedHistoricalRooms(p, history)
	if _, has := history["3"]; has {
		t.Fatal("conflicting observations selected a room")
	}
}
