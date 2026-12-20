// Package preferences aggregates explicitly confirmed historical observations.
package preferences

import (
	"math"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

// Observation is one confirmed match between a historical entry and an active
// activity. Proposed or stale matches must not be passed to Aggregate.
type Observation struct {
	ActivityID string
	Day        domain.Day
	Period     uint8
	Room       string
}

// Frequency contains independent weekday, period, and room frequencies.
type Frequency struct {
	Count        int
	Days         map[domain.Day]int
	Periods      map[uint8]int
	Rooms        map[string]int
	InferredRoom bool `json:",omitempty"`
}

// Set is immutable after construction by Aggregate and keyed by activity ID.
type Set map[string]Frequency

// Clone returns an independent copy suitable for sharing with concurrent evaluators.
func (set Set) Clone() Set {
	if len(set) == 0 {
		return nil
	}
	copySet := make(Set, len(set))
	for activityID, frequency := range set {
		cloned := Frequency{Count: frequency.Count, Days: make(map[domain.Day]int, len(frequency.Days)), Periods: make(map[uint8]int, len(frequency.Periods)), Rooms: make(map[string]int, len(frequency.Rooms)), InferredRoom: frequency.InferredRoom}
		for key, count := range frequency.Days {
			cloned.Days[key] = count
		}
		for key, count := range frequency.Periods {
			cloned.Periods[key] = count
		}
		for key, count := range frequency.Rooms {
			cloned.Rooms[key] = count
		}
		copySet[activityID] = cloned
	}
	return copySet
}

// Aggregate counts only observations with an activity ID and a valid weekday
// and period. Room observations are optional and normalized case-insensitively.
func Aggregate(observations []Observation) Set {
	out := make(Set)
	for _, observation := range observations {
		if observation.ActivityID == "" || observation.Day > domain.Saturday || observation.Period == 0 {
			continue
		}
		frequency, ok := out[observation.ActivityID]
		if !ok {
			frequency = Frequency{Days: make(map[domain.Day]int), Periods: make(map[uint8]int), Rooms: make(map[string]int)}
		}
		frequency.Count++
		frequency.Days[observation.Day]++
		frequency.Periods[observation.Period]++
		if room := normalize(observation.Room); room != "" {
			frequency.Rooms[room]++
		}
		out[observation.ActivityID] = frequency
	}
	return out
}

// Penalty returns a confidence-scaled mismatch score from 0 to 100.
// Confidence grows with sample count and saturates after five observations.
func Penalty(f Frequency, day domain.Day, period uint8, room string, roomAvailable bool) int {
	if f.Count == 0 {
		return 0
	}
	confidence := min(f.Count, 5)
	var mismatch float64
	if len(f.Days) > 0 {
		mismatch += 1 - float64(f.Days[day])/float64(f.Count)
	}
	if len(f.Periods) > 0 {
		mismatch += 1 - float64(f.Periods[period])/float64(f.Count)
	}
	if roomAvailable && normalize(room) != "" && len(f.Rooms) > 0 {
		roomCount := 0
		for key, count := range f.Rooms {
			if key == normalize(room) {
				roomCount = count
				break
			}
		}
		roomTotal := 0
		for _, count := range f.Rooms {
			roomTotal += count
		}
		roomMismatch := 1 - float64(roomCount)/float64(roomTotal)
		if f.InferredRoom {
			roomMismatch /= float64(confidence)
		}
		mismatch += roomMismatch
	}
	if mismatch <= 0 {
		return 0
	}
	// Keep the criterion deliberately weak: at most 60 raw points, weighted by
	// the fraction of the five-observation confidence window that is populated.
	return int(math.Round(20 * mismatch * float64(confidence) / 5))
}

func normalize(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

// RoomFrequency identifies an exact normalized catalogue room in confirmed history.
func RoomFrequency(f Frequency, room string) int { return f.Rooms[normalize(room)] }

// RetainUniqueRooms discards room-only hints unless the catalogue resolves
// their exact normalized name to exactly one physical room.
func (set Set) RetainUniqueRooms(names []string) {
	counts := make(map[string]int, len(names))
	for _, name := range names {
		counts[normalize(name)]++
	}
	for _, f := range set {
		for name := range f.Rooms {
			if counts[name] != 1 {
				delete(f.Rooms, name)
			}
		}
	}
}
