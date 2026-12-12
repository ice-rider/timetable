package historical

import (
	"regexp"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/ttx"
)

var (
	monthName = regexp.MustCompile("(?i)^(январ|феврал|март|апрел|ма[йя]|июн|июл|август|сентябр|октябр|ноябр|декабр)")
	dayNumber = regexp.MustCompile("^[0-9]{1,2}([[:space:]]|$)")
)

// matrixEntries recognises repeated column groups. A generic "month" heading
// is also used in weekly exports, so the actual rows determine the format.
func matrixEntries(s *sheet.Sheet) (SheetReport, []Entry, bool) {
	for h := 0; h <= min(12, s.MaxRow); h++ {
		if h > 0 && strings.Contains(normalize(visible(s, h, 1)), "пары") && strings.Contains(normalize(visible(s, h, 4)), "недел") {
			var columns []int
			for c := 5; c+3 <= s.MaxCol; c++ {
				if strings.Contains(normalize(visible(s, h, c)), "дисцип") && strings.Contains(normalize(visible(s, h, c+2)), "препод") {
					columns = append(columns, c)
				}
			}
			if len(columns) > 0 {
				return numberedBlocks(s, h, columns)
			}
		}
		var columns []int
		for c := 2; c+2 <= s.MaxCol; c++ {
			if visible(s, h, c) != "" && strings.HasPrefix(normalize(visible(s, h, c+1)), "время") {
				columns = append(columns, c)
			}
		}
		if len(columns) == 0 {
			continue
		}
		dated, compact := 0, 0
		for r := h + 1; r <= s.MaxRow; r++ {
			label := normalize(visible(s, r, 1))
			if monthName.MatchString(visible(s, r, 0)) && dayNumber.MatchString(label) {
				dated++
			}
			if visible(s, r, 0) == "" && (strings.Contains(label, "над чертой") || strings.Contains(label, "под чертой")) {
				compact++
			}
		}
		if dated >= 2 && compact == 0 {
			return timeBlocks(s, h, columns, FormatDated)
		}
		if compact >= 2 && dated == 0 {
			return timeBlocks(s, h, columns, FormatCompact)
		}
	}
	return SheetReport{}, nil, false
}

func matrixReport(s *sheet.Sheet, f Format, entries []Entry, skipped int) (SheetReport, []Entry, bool) {
	r := SheetReport{Sheet: s.Name, Format: f, Status: StatusParsed, Parsed: len(entries), Skipped: skipped}
	if skipped > 0 || len(entries) == 0 {
		r.Status = StatusReview
		r.Ambiguities = append(r.Ambiguities, "неполные блоки требуют сверки")
	}
	if f == FormatDated {
		r.Status = StatusReview
		r.Ambiguities = append(r.Ambiguities, "подтвердите год проведения по источнику")
	}
	return r, entries, true
}

func timeBlocks(s *sheet.Sheet, h int, cols []int, f Format) (SheetReport, []Entry, bool) {
	var entries []Entry
	skipped := 0
	for _, c := range cols {
		for r := h + 1; r <= s.MaxRow; r++ {
			if !s.IsOwner(sheet.Pos{Row: r, Col: c}) || visible(s, r, c) == "" {
				continue
			}
			start, end := parseTime(visible(s, r, c+1))
			if start == "" || r+1 > s.MaxRow || visible(s, r+1, c) == "" || s.Owner(sheet.Pos{Row: r + 1, Col: c + 1}) != s.Owner(sheet.Pos{Row: r, Col: c + 1}) {
				skipped++
				continue
			}
			e := Entry{StartTime: start, EndTime: end, Groups: []string{visible(s, h, c)}, Discipline: visible(s, r+1, c), Room: visible(s, r, c+2), Note: visible(s, r, c+3), Ref: ttx.Ref{Sheet: s.Name, Row: r + 1, Col: sheet.ColName(c)}}
			if r+2 <= s.MaxRow && s.Owner(sheet.Pos{Row: r + 2, Col: c + 1}) == s.Owner(sheet.Pos{Row: r, Col: c + 1}) {
				e.Teachers = splitValues(visible(s, r+2, c))
			}
			label := normalize(visible(s, r, 1))
			if f == FormatDated {
				if !monthName.MatchString(visible(s, r, 0)) || !dayNumber.MatchString(label) {
					skipped++
					continue
				}
				e.DateLabel = visible(s, r, 0) + " " + label
			} else {
				switch {
				case strings.Contains(label, "над чертой"):
					e.Parity = "odd"
				case strings.Contains(label, "под чертой"):
					e.Parity = "even"
				default:
					skipped++
					continue
				}
				e.Day = strings.TrimSpace(strings.Split(label, "(")[0])
			}
			entries = append(entries, e)
			r += 2
		}
	}
	return matrixReport(s, f, entries, skipped)
}

func numberedBlocks(s *sheet.Sheet, h int, cols []int) (SheetReport, []Entry, bool) {
	var entries []Entry
	skipped := 0
	for _, c := range cols {
		for r := h + 1; r <= s.MaxRow; r++ {
			pos := sheet.Pos{Row: r, Col: c}
			if !s.IsOwner(pos) || visible(s, r, c) == "" {
				continue
			}
			period := parsePeriod(visible(s, r, 1))
			if period == 0 || visible(s, h-1, c) == "" {
				skipped++
				continue
			}
			start, _ := parseTime(visible(s, r, 2))
			end, _ := parseTime(visible(s, r, 3))
			e := Entry{Groups: []string{visible(s, h-1, c)}, Day: visible(s, r, 0), Period: period, StartTime: start, EndTime: end, Discipline: visible(s, r, c), Teachers: splitValues(visible(s, r, c+2)), Room: visible(s, r, c+3), Note: visible(s, r, c+4), Ref: ttx.Ref{Sheet: s.Name, Row: r + 1, Col: sheet.ColName(c)}}
			switch normalize(visible(s, r, 4)) {
			case "над", "над чертой", "нечетная", "нечётная":
				e.Parity = "odd"
			case "под", "под чертой", "четная", "чётная":
				e.Parity = "even"
			default:
				e.WeekLabel = visible(s, r, 4)
			}
			entries = append(entries, e)
		}
	}
	report, entries, ok := matrixReport(s, FormatIE, entries, skipped)
	for _, e := range entries {
		if e.Parity == "" {
			report.Status = StatusReview
			report.Ambiguities = append(report.Ambiguities, "проверьте обозначения недель")
			break
		}
	}
	return report, entries, ok
}
