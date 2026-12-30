// Package physicaleducation reads workbook preferences for ordinary OFP classes.
package physicaleducation

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

// DisplayRoom is the label shown for the shared physical education facility, not a reservable room.
const DisplayRoom = "3-2__"

// Preference records a group's requested physical education period and the row supplying it.
type Preference struct {
	Sheet  string     `json:"sheet"`
	Row    int        `json:"row"`
	Group  string     `json:"group"`
	Day    domain.Day `json:"day"`
	Period uint8      `json:"period"`
	Start  string     `json:"start"`
	End    string     `json:"end"`
}

// Issue locates a workbook row whose group or time requires review.
type Issue struct {
	Sheet string `json:"sheet"`
	Row   int    `json:"row"`
	Code  string `json:"code"`
}

var timePattern = regexp.MustCompile(`(?i)^\s*([^,]+),\s*([0-9]{1,2}:[0-9]{2})\s*[-–—]\s*([0-9]{1,2}:[0-9]{2})\s*\(\s*([0-9]{1,2})\s+пар[аыуе]\s*\)\s*$`)

var weekdays = map[string]domain.Day{
	"понедельник": domain.Monday, "вторник": domain.Tuesday, "среда": domain.Wednesday,
	"четверг": domain.Thursday, "пятница": domain.Friday, "суббота": domain.Saturday, "воскресенье": domain.Sunday,
}

// Parse reads group preferences and returns row-level issues separately from usable time slots.
func Parse(wb *sheet.Workbook) ([]Preference, []Issue) {
	var rows []Preference
	var issues []Issue
	for _, s := range wb.Sheets {
		for row := 0; row <= min(s.MaxRow, 29); row++ {
			group, when := -1, -1
			for col := 0; col <= s.MaxCol; col++ {
				label := strings.Join(strings.Fields(strings.ToLower(s.At(sheet.Pos{Row: row, Col: col}))), " ")
				if strings.Contains(label, "групп") {
					group = col
				}
				if strings.Contains(label, "офп") || strings.Contains(label, "общая физическая подготовка") {
					when = col
				}
			}
			if group < 0 || when < 0 {
				continue
			}
			for i := row + 1; i <= s.MaxRow; i++ {
				g := strings.TrimSpace(s.At(sheet.Pos{Row: i, Col: group}))
				value := strings.TrimSpace(s.At(sheet.Pos{Row: i, Col: when}))
				if g == "" && value == "" {
					continue
				}
				p, ok := parseTime(value)
				p.Group, p.Sheet, p.Row = g, s.Name, i+1
				switch {
				case g == "":
					issues = append(issues, Issue{s.Name, i + 1, "missing_group"})
				case !ok:
					issues = append(issues, Issue{s.Name, i + 1, "invalid_time"})
				default:
					rows = append(rows, p)
				}
			}
			break
		}
	}
	return rows, issues
}

func parseTime(text string) (Preference, bool) {
	m := timePattern.FindStringSubmatch(text)
	if m == nil {
		return Preference{}, false
	}
	day, ok := weekdays[strings.ToLower(strings.TrimSpace(m[1]))]
	if !ok {
		return Preference{}, false
	}
	start, e1 := time.Parse("15:04", m[2])
	end, e2 := time.Parse("15:04", m[3])
	period, err := strconv.ParseUint(m[4], 10, 8)
	if e1 != nil || e2 != nil || err != nil || !start.Before(end) || period < 1 || period > 16 {
		return Preference{}, false
	}
	return Preference{Day: day, Period: uint8(period), Start: start.Format("15:04"), End: end.Format("15:04")}, true
}
