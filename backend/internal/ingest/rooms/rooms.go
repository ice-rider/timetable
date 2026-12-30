// Package rooms parses room-catalogue worksheets into source-preserving records.
package rooms

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

// Room is a parsed source row. Text fields retain their trimmed source spelling; Capacity is
// nil when the source value is missing, unknown, or not a positive integer.
type Room struct {
	Sheet       string
	Row         int
	Building    string
	Number      string
	Type        string
	Purpose     string
	Floor       string
	Status      string
	StatusCode  string
	Capacity    *int
	CapacityRaw string
	Department  string
	Equipment   string
	Eligible    bool
}

// Issue describes a row that needs reconciliation or cannot be offered for assignment.
type Issue struct {
	Sheet   string
	Row     int
	Code    string
	Message string
}

// Result retains complete and incomplete source rows. Rows excluded from room assignment remain
// present with Eligible=false so callers can expose them for reconciliation.
type Result struct {
	Rooms  []Room
	Issues []Issue
}

type columns struct {
	building, number, typ, purpose, status, capacity, department, equipment, floor int
}

var aliases = map[string][]string{
	"floor":      {"этаж", "floor"},
	"building":   {"корпус", "здание", "номер корпуса", "building"},
	"number":     {"кабинет", "аудитория", "номер кабинета", "номер аудитории", "ауд", "room", "room number"},
	"type":       {"тип", "тип аудитории", "тип кабинета", "тип учебного помещения", "type"},
	"purpose":    {"назначение", "назначение аудитории", "purpose"},
	"status":     {"состояние", "статус", "состояние аудитории", "status"},
	"capacity":   {"вместимость", "количество мест", "мест", "capacity"},
	"department": {"ответственное подразделение", "подразделение", "ответственная кафедра", "кафедра", "department"},
	"equipment":  {"оснащение", "оборудование", "оборудованность", "обеспечение", "equipment"},
}

// Parse scans each worksheet for the first row containing building and room-number headers,
// then parses all non-empty rows below it. Unrecognized worksheets are ignored.
func Parse(wb *sheet.Workbook) Result {
	var out Result
	if wb == nil {
		return out
	}
	for _, s := range wb.Sheets {
		if s == nil {
			continue
		}
		header, cols, ok := findHeader(s)
		if !ok {
			continue
		}
		for row := header + 1; row <= s.MaxRow; row++ {
			r := parseRow(s, row, cols)
			if empty(r) {
				continue
			}
			out.Rooms = append(out.Rooms, r)
		}
	}

	// A room number is only unique inside a building. Exclude every row sharing a key so input
	// order never decides which duplicate becomes assignable.
	duplicates := map[string]int{}
	for _, r := range out.Rooms {
		if r.Building != "" && r.Number != "" {
			duplicates[key(r.Building, r.Number)]++
		}
	}
	for i := range out.Rooms {
		r := &out.Rooms[i]
		if duplicates[key(r.Building, r.Number)] > 1 && r.Building != "" && r.Number != "" {
			out.Issues = append(out.Issues, Issue{r.Sheet, r.Row, "duplicate_room", "Повтор номера аудитории в одном корпусе; требуется сверка"})
			r.Eligible = false
			continue
		}
		r.Eligible = r.Building != "" && r.Number != "" && r.Type != "" && r.Capacity != nil && IsSchedulable(r.StatusCode, *r.Capacity)
		if r.Building == "" || r.Number == "" || r.Type == "" {
			missing := make([]string, 0, 3)
			if r.Building == "" {
				missing = append(missing, "корпус")
			}
			if r.Number == "" {
				missing = append(missing, "номер")
			}
			if r.Type == "" {
				missing = append(missing, "тип аудитории")
			}
			out.Issues = append(out.Issues, Issue{r.Sheet, r.Row, "incomplete_room", "Не заполнено: " + strings.Join(missing, ", ")})
		}
		if r.Purpose == "" || r.Department == "" {
			out.Issues = append(out.Issues, Issue{r.Sheet, r.Row, "incomplete_metadata", "Не заполнено назначение или ответственное подразделение"})
		}
		if r.Capacity == nil {
			out.Issues = append(out.Issues, Issue{r.Sheet, r.Row, "invalid_capacity", "Вместимость отсутствует, неизвестна или не является положительным целым числом"})
		}
		if r.StatusCode != "available" {
			code, message := "unavailable_room", "Аудитория не отмечена как доступная"
			if r.StatusCode == "repair" {
				code, message = "room_in_repair", "Аудитория находится на ремонте"
			}
			out.Issues = append(out.Issues, Issue{r.Sheet, r.Row, code, message})
		}
	}
	return out
}

func findHeader(s *sheet.Sheet) (int, columns, bool) {
	for row := 0; row <= s.MaxRow; row++ {
		found := map[string]int{}
		name, teachingType := -1, false
		for col := 0; col <= s.MaxCol; col++ {
			v := normalize(s.At(sheet.Pos{Row: row, Col: col}))
			if v == "название" && name < 0 {
				name = col
			}
			if v == "тип учебного помещения" {
				teachingType = true
			}
			for field, names := range aliases {
				for _, name := range names {
					if v == normalize(name) {
						if _, exists := found[field]; !exists {
							found[field] = col
						}
					}
				}
			}
		}
		building, hasBuilding := found["building"]
		number, hasNumber := found["number"]
		// "Название" is a room number only in the institutional catalogue schema.
		if !hasNumber && name >= 0 && teachingType && column(found, "capacity") >= 0 && column(found, "status") >= 0 {
			number, hasNumber = name, true
		}
		if hasBuilding && hasNumber {
			return row, columns{
				building: building, number: number, typ: column(found, "type"), purpose: column(found, "purpose"),
				status: column(found, "status"), capacity: column(found, "capacity"), department: column(found, "department"),
				equipment: column(found, "equipment"), floor: column(found, "floor"),
			}, true
		}
	}
	return 0, columns{}, false
}

func column(found map[string]int, key string) int {
	if col, ok := found[key]; ok {
		return col
	}
	return -1
}

func parseRow(s *sheet.Sheet, row int, c columns) Room {
	r := Room{Sheet: s.Name, Row: row + 1}
	r.Building = at(s, row, c.building)
	r.Number = at(s, row, c.number)
	r.Type = at(s, row, c.typ)
	r.Purpose = at(s, row, c.purpose)
	r.Status = at(s, row, c.status)
	r.StatusCode = NormalizeStatus(r.Status)
	r.CapacityRaw = at(s, row, c.capacity)
	if n, err := strconv.Atoi(strings.TrimSpace(r.CapacityRaw)); err == nil && n > 0 {
		r.Capacity = &n
	}
	r.Department = at(s, row, c.department)
	r.Floor = at(s, row, c.floor)
	r.Equipment = at(s, row, c.equipment)
	return r
}

func at(s *sheet.Sheet, row, col int) string {
	if col < 0 {
		return ""
	}
	return strings.TrimSpace(s.At(sheet.Pos{Row: row, Col: col}))
}

func empty(r Room) bool {
	return r.Building == "" && r.Number == "" && r.Type == "" && r.Purpose == "" && r.Status == "" &&
		r.CapacityRaw == "" && r.Department == "" && r.Equipment == ""
}

// NormalizeStatus interprets both canonical and source room statuses.
func NormalizeStatus(v string) string {
	switch normalize(v) {
	case "", "неизвестно", "неизвестен", "неизвестна", "не указано", "unknown":
		return "unknown"
	case "ремонт", "на ремонте", "в ремонте", "капитальный ремонт", "закрыта на ремонт", "repair":
		return "repair"
	case "в эксплуатации", "эксплуатация", "эксплуатируется", "available", "active", "operational":
		return "available"
	case "недоступна", "недоступен", "не рабочая", "не работает", "закрыта", "закрыт", "не используется", "выведена из эксплуатации", "unavailable", "closed":
		return "unavailable"
	default:
		return "unknown"
	}
}

func normalize(v string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.TrimSpace(v)) {
		if unicode.IsSpace(r) || r == '_' || r == '-' {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		if r == 'ё' {
			r = 'е'
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func key(building, number string) string {
	return fmt.Sprintf("%s\x00%s", normalize(building), normalize(number))
}

// IsSchedulable requires explicit operational status and a positive capacity.
func IsSchedulable(status string, capacity int) bool {
	return capacity > 0 && NormalizeStatus(status) == "available"
}
