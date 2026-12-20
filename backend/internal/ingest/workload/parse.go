// Package workload converts Tandem workload worksheets to a portable planning dataset.
package workload

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

type sourceRow struct {
	sheet                                                                             string
	number                                                                            int
	stream, kind, streamType, event, hours, teachers, division, element, lines, total string
}

func readRows(wb *sheet.Workbook) []sourceRow {
	var rows []sourceRow
	for _, s := range wb.Sheets {
		header, cols := findHeader(s)
		if header < 0 {
			continue
		}
		for i := header + 2; i <= s.MaxRow; i++ {
			get := func(name string) string {
				col, ok := cols[name]
				if !ok {
					return ""
				}
				return strings.TrimSpace(s.At(sheet.Pos{Row: i, Col: col}))
			}
			r := sourceRow{s.Name, i + 1, get("Поток"), get("Вид потока"), get("Тип потока"), get("Мероприятие"), get("Нагрузка"), get("Преподаватель"), get("Способ деления"), get("Элемент деления"), get("Строки"), get("ОБ")}
			if r.stream != "" || r.event != "" || r.lines != "" || r.hours != "" || r.teachers != "" || r.kind != "" || r.division != "" || r.element != "" {
				rows = append(rows, r)
			}
		}
	}
	return rows
}

func findHeader(s *sheet.Sheet) (int, map[string]int) {
	for row := 0; row <= min(s.MaxRow, 29); row++ {
		cols := map[string]int{}
		for col := 0; col <= s.MaxCol; col++ {
			name := strings.TrimSpace(s.At(sheet.Pos{Row: row, Col: col}))
			if name != "" {
				cols[name] = col
			}
			if strings.TrimSpace(s.At(sheet.Pos{Row: row + 1, Col: col})) == "ОБ" {
				cols["ОБ"] = col
			}
		}
		_, stream := cols["Поток"]
		_, lines := cols["Строки"]
		if stream && lines {
			return row, cols
		}
	}
	return -1, nil
}

var eventPattern = regexp.MustCompile(`\s*\([^()]*?([А-ЯA-Z]+)\s*№\s*([0-9]+)\s*\)\s*$`)
var entryPattern = regexp.MustCompile(`([0-9]+)\s+—\s+([^\s,]+),\s*([0-9]+)\s+курс,\s*(.+?),\s*(очно-заочн|очн-заочн|заочн|очн)(?:[,\s]|$)`)
var teacherPattern = regexp.MustCompile(`([^()]+)\(([^()]*)\)`)

type entry struct {
	group, program, form string
	size, course         int
}

func parseEntries(r sourceRow, planWidth int) ([]entry, string) {
	matches := entryPattern.FindAllStringSubmatchIndex(r.lines, -1)
	if len(matches) == 0 {
		return nil, "invalid_audience"
	}
	forms := map[string]string{"очн": "full_time", "очн-заочн": "part_time", "очно-заочн": "part_time", "заочн": "correspondence"}
	entries := make([]entry, len(matches))
	var options [][]int
	total, _ := strconv.Atoi(r.total)
	for i, m := range matches {
		value := func(group int) string { return r.lines[m[group*2]:m[group*2+1]] }
		digits := value(1)
		glued := strings.HasSuffix(strings.TrimSpace(r.lines[:m[2]]), "№")
		sizes := []int{}
		if glued {
			if total <= 0 {
				return nil, "ambiguous_counts"
			}
			for width := 1; width <= 3; width++ {
				if len(digits)-width >= 3 && digits[len(digits)-width] != '0' {
					size, _ := strconv.Atoi(digits[len(digits)-width:])
					sizes = append(sizes, size)
				}
			}
			if planWidth >= 3 && planWidth < len(digits) && len(digits)-planWidth <= 3 {
				preferred, _ := strconv.Atoi(digits[planWidth:])
				if preferred > 0 {
					sizes = append([]int{preferred}, sizes...)
				}
			}
		} else if size, err := strconv.Atoi(digits); err == nil && size > 0 {
			sizes = append(sizes, size)
		}
		if len(sizes) == 0 {
			return nil, "invalid_count"
		}
		course, _ := strconv.Atoi(value(3))
		entries[i] = entry{group: value(2), course: course, program: value(4), form: forms[value(5)], size: sizes[0]}
		options = append(options, sizes)
	}
	if total <= 0 {
		return entries, ""
	}
	sizes, ok := matchTotal(options, total)
	if !ok {
		return nil, "counts_do_not_match"
	}
	for i, size := range sizes {
		entries[i].size = size
	}
	return entries, ""
}

// matchTotal keeps one predecessor per reachable sum and bounds work for malformed rows.
func matchTotal(options [][]int, total int) ([]int, bool) {
	choices := make([]int, len(options))
	sum := 0
	for i, sizes := range options {
		choices[i] = sizes[0]
		sum += sizes[0]
	}
	if sum == total {
		return choices, true
	}
	if total > 10000 || len(options) > 500 {
		return nil, false
	}
	paths := make([]map[int]int, len(options)+1)
	paths[0] = map[int]int{0: 0}
	for i, sizes := range options {
		next := map[int]int{}
		for _, size := range sizes {
			for previous := range paths[i] {
				sum := previous + size
				if _, exists := next[sum]; sum <= total && !exists {
					next[sum] = size
				}
			}
		}
		paths[i+1] = next
	}
	for i := len(options); i > 0; i-- {
		size, ok := paths[i][total]
		if !ok {
			return nil, false
		}
		choices[i-1] = size
		total -= size
	}
	return choices, true
}

func unsupportedWorkbook() error {
	return fmt.Errorf("workbook has no workload rows")
}
