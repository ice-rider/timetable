// Package vucdays imports group-specific military-training weekdays.
package vucdays

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

// Record links a group to its normalized military-training weekday and retains the source note.
type Record struct {
	GroupKey string
	Day      string
	RawDay   string
	Sheet    string
	Row      int
}

// Issue locates a row whose group or military-training weekday could not be read.
type Issue struct {
	Sheet string
	Row   int
	Code  string
}

// RowRef identifies a physical workbook row by sheet name and one-based row number.
type RowRef struct {
	Sheet string `json:"sheet"`
	Row   int    `json:"row"`
}

// Correction is an explicit, reviewed mapping for one physical workbook row.
type Correction struct {
	RowRef
	Group   string `json:"group,omitempty"`
	Day     string `json:"day,omitempty"`
	Exclude bool   `json:"exclude,omitempty"`
}

// Result separates usable group weekdays from source rows that need review.
type Result struct {
	Records []Record
	Issues  []Issue
}

var qualifiers = regexp.MustCompile(`\s*\([^)]*\)`)

// Parse reads the source's first two columns as exact group key and weekday note.
// It deliberately leaves group matching to the import preview where the base dataset exists.
func Parse(wb *sheet.Workbook) (Result, error) {
	return ParseReviewed(wb, nil)
}

// ParseReviewed applies row-specific corrections or exclusions before parsing group weekdays.
func ParseReviewed(wb *sheet.Workbook, corrections []Correction) (Result, error) {
	if wb == nil || len(wb.Sheets) == 0 {
		return Result{}, fmt.Errorf("VUC workbook has no worksheets")
	}
	pending := make(map[RowRef]Correction, len(corrections))
	for _, correction := range corrections {
		if correction.Row < 1 || correction.Sheet == "" || correction.Exclude && (correction.Group != "" || correction.Day != "") || !correction.Exclude && correction.Group == "" && correction.Day == "" {
			return Result{}, fmt.Errorf("invalid VUC row correction")
		}
		if correction.Day != "" {
			if _, ok := NormalizeDay(correction.Day); !ok {
				return Result{}, fmt.Errorf("invalid corrected VUC day")
			}
		}
		if _, exists := pending[correction.RowRef]; exists {
			return Result{}, fmt.Errorf("duplicate VUC row correction")
		}
		pending[correction.RowRef] = correction
	}
	result := Result{}
	for _, ws := range wb.Sheets {
		for row := 0; row <= ws.MaxRow; row++ {
			group := strings.TrimSpace(ws.At(sheet.Pos{Row: row, Col: 0}))
			rawDay := strings.TrimSpace(ws.At(sheet.Pos{Row: row, Col: 1}))
			if group == "" && rawDay == "" {
				continue
			}
			if headerRow(group, rawDay) {
				continue
			}
			originalDay := rawDay
			ref := RowRef{Sheet: ws.Name, Row: row + 1}
			if correction, ok := pending[ref]; ok {
				delete(pending, ref)
				if correction.Exclude {
					continue
				}
				if correction.Group != "" {
					group = correction.Group
				}
				if correction.Day != "" {
					rawDay = correction.Day
				}
			}
			if group == "" {
				result.Issues = append(result.Issues, Issue{ws.Name, row + 1, "group_missing"})
				continue
			}
			if rawDay == "" {
				result.Issues = append(result.Issues, Issue{ws.Name, row + 1, "day_missing"})
				continue
			}
			day, ok := NormalizeDay(rawDay)
			if !ok {
				result.Issues = append(result.Issues, Issue{ws.Name, row + 1, "day_unknown"})
				continue
			}
			note := rawDay
			if originalDay != "" && originalDay != rawDay {
				note = originalDay + " (уточнено: " + day + ")"
			}
			result.Records = append(result.Records, Record{GroupKey: group, Day: day, RawDay: note, Sheet: ws.Name, Row: row + 1})
		}
	}
	if len(pending) > 0 {
		return Result{}, fmt.Errorf("VUC correction refers to an unknown source row")
	}
	return result, nil
}

// NormalizeDay maps a Russian weekday and optional parenthetical note to the engine day code.
func NormalizeDay(raw string) (string, bool) {
	base := qualifiers.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), " ")
	base = strings.Trim(base, " \t.,;:-")
	fields := strings.Fields(base)
	if len(fields) == 0 {
		return "", false
	}
	base = fields[0]
	switch base {
	case "пн", "пон", "понед", "понедельник", "mo", "mon", "monday":
		return "MO", true
	case "вт", "втор", "вторник", "tu", "tue", "tuesday":
		return "TU", true
	case "ср", "среда", "среди", "we", "wed", "wednesday":
		return "WE", true
	case "чт", "чет", "четверг", "th", "thu", "thursday":
		return "TH", true
	case "пт", "пят", "пятница", "fr", "fri", "friday":
		return "FR", true
	case "сб", "суб", "суббота", "sa", "sat", "saturday":
		return "SA", true
	case "вс", "воскр", "воскресенье", "su", "sun", "sunday":
		return "SU", true
	default:
		return "", false
	}
}

func headerRow(group, day string) bool {
	g, d := strings.ToLower(strings.TrimSpace(group)), strings.ToLower(strings.TrimSpace(day))
	return (strings.Contains(g, "групп") || g == "group") &&
		(strings.Contains(d, "день") || strings.Contains(d, "вук") || d == "day")
}
