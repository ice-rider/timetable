package generation

import (
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/history/preferences"
)

// An exact confirmed activity always comes first. A different cohort with
// the same discipline, kind, room type and known department only borrows the
// room if distinct workload items corroborate a unique catalogue room.
// Never transfer days/times, and never decide between inconsistent labels.
func addCorroboratedHistoricalRooms(p *engine.Problem, history preferences.Set) {
	if len(history) == 0 {
		return
	}
	normalize := func(name string) string {
		return strings.ToLower(strings.Join(strings.Fields(name), " "))
	}
	names := make([]string, 0, len(p.Rooms))
	roomNames := make(map[string]int, len(p.Rooms))
	for _, room := range p.Rooms {
		names = append(names, room.Name)
		roomNames[normalize(room.Name)]++
	}
	type key struct {
		discipline                 int32
		kind, roomType, department string
	}
	type evidence struct {
		room     string
		items    map[int64]struct{}
		conflict bool
	}
	keys := func(l engine.Lesson) key { return key{l.Discipline, l.Kind, l.RoomType, l.DepartmentKey} }
	bySubject := make(map[key]*evidence)
	for _, lesson := range p.Lessons {
		if !lesson.RequiresRoom() || lesson.DepartmentKey == "" {
			continue
		}
		known := history[strconv.FormatInt(int64(lesson.ID), 10)].Rooms
		if len(known) == 0 {
			continue
		}
		k := keys(lesson)
		entry := bySubject[k]
		if entry == nil {
			entry = &evidence{items: make(map[int64]struct{})}
			bySubject[k] = entry
		}
		for name := range known {
			if roomNames[name] != 1 || entry.room != "" && entry.room != name {
				entry.conflict = true
			}
			entry.room = name
		}
		entry.items[lesson.Item] = struct{}{}
	}
	history.RetainUniqueRooms(names)
	for _, lesson := range p.Lessons {
		if !lesson.RequiresRoom() || lesson.DepartmentKey == "" {
			continue
		}
		entry := bySubject[keys(lesson)]
		if entry == nil || entry.conflict || len(entry.items) < 2 {
			continue
		}
		id := strconv.FormatInt(int64(lesson.ID), 10)
		frequency := history[id]
		if len(frequency.Rooms) > 0 {
			continue
		}
		// One weak room hint; by design an exact observation of any
		// frequency remains distinguishable from borrowed room data.
		frequency.Rooms = map[string]int{entry.room: 1}
		frequency.InferredRoom = true
		frequency.Count = max(1, frequency.Count)
		history[id] = frequency
	}
}
