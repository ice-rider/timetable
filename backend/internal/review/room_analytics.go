package review

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/ttx"
)

// RoomAnalytics contains slot counts derived only from the uploaded timetable. Missing
// catalogue fields stay unknown; nil availability is deliberately not treated as zero.
type RoomAnalytics struct {
	Rooms                   []RoomUsage   `json:"rooms"`
	WeekBasis               string        `json:"week_basis"`
	EquipmentShortages      []RoomFinding `json:"equipment_shortages"`
	OtherDepartmentUse      []RoomFinding `json:"other_department_use"`
	AvailabilityComplete    bool          `json:"availability_complete"`
	EquipmentDataAvailable  bool          `json:"equipment_data_available"`
	DepartmentDataAvailable bool          `json:"department_data_available"`
	Limitations             []string      `json:"limitations"`
}

// RoomUsage gives the observed and, when source data permits, available periods for one room
// and week. Department is "unknown" when the upload has no confirmed room assignment.
type RoomUsage struct {
	Building              string `json:"building"`
	Department            string `json:"department"`
	Room                  string `json:"room"`
	Week                  string `json:"week"`
	OccupiedPeriods       int    `json:"occupied_periods"`
	AvailablePeriods      *int   `json:"available_periods"`
	Shared                bool   `json:"shared"`
	PhysicalRoomCandidate bool   `json:"physical_room_candidate"`
}

// RoomFinding describes a finding that can be enriched with a reason when source fields exist.
type RoomFinding struct {
	Building   string `json:"building"`
	Department string `json:"department"`
	Room       string `json:"room"`
	Week       string `json:"week,omitempty"`
	Reason     string `json:"reason"`
}

type occupiedKey struct {
	building, room, day, week string
	period                    int
}

type roomWeekKey struct{ building, room, week string }

const (
	unknownBuilding      = "\x00unknown-building"
	unknownBuildingLabel = "неизвестно"
)

func analyzeRooms(b *ttx.Batch) RoomAnalytics {
	weekBasis := "teaching_weeks"
	if len(b.Source.TeachingWeeks) == 0 {
		weekBasis = "parity_cycle"
	}
	a := RoomAnalytics{
		Rooms: []RoomUsage{}, EquipmentShortages: []RoomFinding{}, OtherDepartmentUse: []RoomFinding{},
		WeekBasis:            weekBasis,
		AvailabilityComplete: false, EquipmentDataAvailable: false, DepartmentDataAvailable: false,
		Limitations: []string{},
	}
	weekLabels := roomWeeks(b)
	rooms := make(map[string]ttx.Room, len(b.Rooms))
	roomKeysByName := make(map[string][]string, len(b.Rooms))
	roomCandidate := make(map[string]bool, len(b.Rooms))
	roomShared := make(map[string]bool, len(b.Rooms))
	duplicateRows := make(map[string]bool)
	conflictingRows := make(map[string]bool)
	for _, r := range b.Rooms {
		key := roomKey(r.Building, r.Key)
		if previous, ok := rooms[key]; ok {
			if !duplicateRows[key] {
				a.Limitations = append(a.Limitations, fmt.Sprintf("Повторная запись комнаты %s в корпусе %s сведена к одной строке.", r.Key, r.Building))
				duplicateRows[key] = true
			}
			if !sameRoomMetadata(previous, r) {
				conflictingRows[key] = true
			}
			roomShared[key] = roomShared[key] || r.Type == "sport"
			roomCandidate[key] = roomCandidate[key] && r.Type != "sport" && r.Type != "unknown" && r.Capacity != nil && *r.Capacity > 0
			continue
		}
		rooms[key] = r
		roomKeysByName[r.Key] = append(roomKeysByName[r.Key], key)
		roomShared[key] = r.Type == "sport"
		roomCandidate[key] = r.Type != "sport" && r.Type != "unknown" && r.Capacity != nil && *r.Capacity > 0
	}
	for _, key := range sortedBoolKeys(conflictingRows) {
		roomCandidate[key] = false
		room := rooms[key]
		a.Limitations = append(a.Limitations, fmt.Sprintf("У повторных записей комнаты %s в корпусе %s различаются характеристики; она исключена из кандидатов фонда.", room.Key, room.Building))
	}
	for name := range roomKeysByName {
		slices.Sort(roomKeysByName[name])
	}
	occupied := map[occupiedKey]bool{}
	unknownRooms := map[string]bool{}
	ambiguousNames := map[string]bool{}
	unlistedNames := map[string]bool{}
	for _, l := range b.Lessons {
		if l.Room == "" {
			continue
		}
		keys := roomKeysByName[l.Room]
		key := ""
		if len(keys) == 1 {
			key = keys[0]
		} else {
			key = roomKey(unknownBuilding, l.Room)
			unknownRooms[l.Room] = true
			if len(keys) > 1 {
				ambiguousNames[l.Room] = true
			} else {
				unlistedNames[l.Room] = true
			}
		}
		for _, week := range lessonRoomWeeks(b, l, weekLabels) {
			for d := 0; d < max(l.Duration, 1); d++ {
				building, room := l.Room, l.Room
				if key != "" {
					if r, ok := rooms[key]; ok {
						building, room = r.Building, r.Key
					} else {
						building = unknownBuilding
					}
				}
				occupied[occupiedKey{building, room, l.Day, week, l.Period + d}] = true
			}
		}
	}
	roomSlots := map[roomWeekKey]map[occupiedKey]bool{}
	availabilityComplete := true
	equipmentComplete := true
	departmentComplete := true
	candidateRooms := 0
	physicalAssignments := 0
	for _, key := range roomKeysSorted(rooms) {
		r := rooms[key]
		if !roomCandidate[key] || conflictingRows[key] {
			continue
		}
		candidateRooms++
		if r.Status == "" {
			availabilityComplete = false
			continue
		}
		if r.Status != "operational" {
			continue
		}
		if !r.AvailabilityKnown {
			availabilityComplete = false
			continue
		}
		for _, slot := range r.AvailabilitySlots {
			key := roomWeekKey{r.Building, r.Key, slot.Week}
			if roomSlots[key] == nil {
				roomSlots[key] = map[occupiedKey]bool{}
			}
			slotKey := occupiedKey{r.Building, r.Key, slot.Day, slot.Week, slot.Period}
			roomSlots[key][slotKey] = true
		}
	}
	if candidateRooms == 0 {
		availabilityComplete = false
	}
	for _, name := range sortedBoolKeys(ambiguousNames) {
		a.Limitations = append(a.Limitations, fmt.Sprintf("Номер комнаты %s указан в нескольких корпусах; занятость сохранена в агрегате с неизвестным корпусом.", name))
	}
	for _, name := range sortedBoolKeys(unlistedNames) {
		a.Limitations = append(a.Limitations, fmt.Sprintf("Для занятой комнаты %s нет однозначной записи каталога; занятость сохранена с неизвестным корпусом.", name))
	}
	roomKeys := make([]string, 0, len(rooms))
	for key := range rooms {
		roomKeys = append(roomKeys, key)
	}
	slices.Sort(roomKeys)
	occupiedCounts := make(map[roomWeekKey]int, len(occupied))
	for slot := range occupied {
		occupiedCounts[roomWeekKey{slot.building, slot.room, slot.week}]++
	}
	for _, key := range roomKeys {
		r := rooms[key]
		shared := roomShared[key]
		candidate := roomCandidate[key] && !conflictingRows[key] && r.Status != "repair" && r.Status != "retired"
		for _, week := range weekLabels {
			n := occupiedCounts[roomWeekKey{r.Building, r.Key, week}]
			department := "unknown"
			if !conflictingRows[key] && r.DepartmentConfirmed && r.Department != "" {
				department = r.Department
			} else if candidate || conflictingRows[key] {
				departmentComplete = false
			}
			var available *int
			if conflictingRows[key] {
				availabilityComplete = false
			} else if r.Status == "repair" || r.Status == "retired" {
				zero := 0
				available = &zero
			} else if r.Status == "operational" && r.AvailabilityKnown {
				slots := roomSlots[roomWeekKey{r.Building, r.Key, week}]
				valid := true
				for slot := range occupied {
					if slot.building == r.Building && slot.room == r.Key && slot.week == week && !slots[slot] {
						valid = false
						availabilityComplete = false
						break
					}
				}
				if valid {
					n := len(slots) - n
					if n < 0 {
						valid = false
						availabilityComplete = false
					}
					if valid {
						available = &n
					}
				}
			} else if candidate {
				availabilityComplete = false
			}
			a.Rooms = append(a.Rooms, RoomUsage{Building: r.Building, Department: department, Room: r.Key, Week: week,
				OccupiedPeriods: n, AvailablePeriods: available, Shared: shared, PhysicalRoomCandidate: candidate})
		}
	}
	for _, lesson := range b.Lessons {
		if lesson.Room == "" {
			continue
		}
		physicalAssignments++
		keys := roomKeysByName[lesson.Room]
		if len(keys) != 1 {
			equipmentComplete = false
			departmentComplete = false
			continue
		}
		room := rooms[keys[0]]
		if conflictingRows[keys[0]] || !lesson.EquipmentRequirementKnown || !room.EquipmentKnown {
			equipmentComplete = false
		} else {
			missing := missingEquipment(lesson.RequiredEquipment, room.Equipment)
			if len(missing) > 0 {
				a.EquipmentShortages = append(a.EquipmentShortages, RoomFinding{Building: room.Building, Department: confirmedDepartment(room), Room: room.Key,
					Reason: fmt.Sprintf("занятию %q требуется оснащение: %s", lesson.Discipline, strings.Join(missing, ", "))})
			}
		}
		if conflictingRows[keys[0]] || !lesson.DepartmentConfirmed || !room.DepartmentConfirmed {
			departmentComplete = false
		} else if lesson.Department != room.Department {
			a.OtherDepartmentUse = append(a.OtherDepartmentUse, RoomFinding{Building: room.Building, Department: room.Department, Room: room.Key,
				Reason: fmt.Sprintf("занятие кафедры %q использует комнату кафедры %q", lesson.Department, room.Department)})
		}
	}
	a.AvailabilityComplete = availabilityComplete
	a.EquipmentDataAvailable = equipmentComplete && physicalAssignments > 0
	a.DepartmentDataAvailable = departmentComplete && physicalAssignments > 0
	if physicalAssignments == 0 {
		a.Limitations = append(a.Limitations, "В источнике нет занятий, назначенных в физические комнаты; дефицит оснащения и кафедральное использование не оценивались.")
	}
	if !availabilityComplete {
		a.Limitations = append(a.Limitations, "Доступность полного фонда рассчитана только для комнат с подтверждённым статусом и исчерпывающим списком доступных слотов; для остальных значений неизвестны.")
	}
	if !equipmentComplete {
		a.Limitations = append(a.Limitations, "Дефицит оснащения рассчитан только при явном перечне оборудования комнаты и явных требованиях занятия.")
	}
	if !departmentComplete {
		a.Limitations = append(a.Limitations, "Использование комнат другой кафедры рассчитано только при подтверждённых кафедрах комнаты и занятия.")
	}
	for _, name := range sortedBoolKeys(unknownRooms) {
		for _, week := range weekLabels {
			a.Rooms = append(a.Rooms, RoomUsage{Building: unknownBuildingLabel, Department: "unknown", Room: name, Week: week,
				OccupiedPeriods: occupiedCounts[roomWeekKey{unknownBuilding, name, week}], AvailablePeriods: nil})
		}
	}
	slices.SortFunc(a.Rooms, func(x, y RoomUsage) int {
		if n := cmp.Compare(x.Building, y.Building); n != 0 {
			return n
		}
		if n := cmp.Compare(x.Department, y.Department); n != 0 {
			return n
		}
		if n := cmp.Compare(x.Room, y.Room); n != 0 {
			return n
		}
		return cmp.Compare(x.Week, y.Week)
	})
	return a
}

func roomKeysSorted(rooms map[string]ttx.Room) []string {
	keys := make([]string, 0, len(rooms))
	for key := range rooms {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func missingEquipment(required, available []string) []string {
	have := make(map[string]bool, len(available))
	for _, item := range available {
		have[strings.ToLower(strings.TrimSpace(item))] = true
	}
	missing := make([]string, 0)
	for _, item := range required {
		item = strings.TrimSpace(item)
		if item != "" && !have[strings.ToLower(item)] {
			missing = append(missing, item)
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}

func confirmedDepartment(room ttx.Room) string {
	if room.DepartmentConfirmed && room.Department != "" {
		return room.Department
	}
	return "unknown"
}

func roomKey(building, name string) string { return building + "\x00" + name }

func sameRoomMetadata(a, b ttx.Room) bool {
	if a.Key != b.Key || a.Building != b.Building || a.Type != b.Type || a.Title != b.Title ||
		a.Status != b.Status || a.AvailabilityKnown != b.AvailabilityKnown ||
		a.EquipmentKnown != b.EquipmentKnown || a.Department != b.Department || a.DepartmentConfirmed != b.DepartmentConfirmed ||
		!slices.Equal(a.Equipment, b.Equipment) || !slices.Equal(a.AvailabilitySlots, b.AvailabilitySlots) {
		return false
	}
	if a.Capacity == nil || b.Capacity == nil {
		return a.Capacity == nil && b.Capacity == nil
	}
	return *a.Capacity == *b.Capacity
}

func sortedBoolKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func roomWeeks(b *ttx.Batch) []string {
	if len(b.Source.TeachingWeeks) == 0 {
		return []string{"odd", "even"}
	}
	weeks := make([]string, 0, len(b.Source.TeachingWeeks))
	for _, w := range b.Source.TeachingWeeks {
		weeks = append(weeks, strconv.Itoa(w))
	}
	slices.SortFunc(weeks, func(x, y string) int { a, _ := strconv.Atoi(x); c, _ := strconv.Atoi(y); return cmp.Compare(a, c) })
	return slices.Compact(weeks)
}

func lessonRoomWeeks(b *ttx.Batch, l ttx.Lesson, all []string) []string {
	if len(l.Weeks) > 0 {
		out := make([]string, 0, len(l.Weeks))
		for _, w := range l.Weeks {
			out = append(out, strconv.Itoa(w))
		}
		return out
	}
	if len(b.Source.TeachingWeeks) == 0 {
		switch l.Parity {
		case "odd":
			return []string{"odd"}
		case "even":
			return []string{"even"}
		default:
			return all
		}
	}
	var out []string
	for _, w := range b.Source.TeachingWeeks {
		if (l.Parity == "odd" && w%2 == 0) || (l.Parity == "even" && w%2 != 0) {
			continue
		}
		out = append(out, strconv.Itoa(w))
	}
	return out
}
