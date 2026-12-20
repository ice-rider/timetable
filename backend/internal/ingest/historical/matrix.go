package historical

import (
	"regexp"
	"slices"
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
				report, entries, ok := numberedBlocks(s, h, columns)
				entries = dedupeMatrixStreams(entries)
				report.Parsed = len(entries)
				return report, entries, ok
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
			report, entries, ok := timeBlocks(s, h, columns, FormatDated)
			entries = dedupeMatrixStreams(entries)
			report.Parsed = len(entries)
			return report, entries, ok
		}
		if compact >= 2 && dated == 0 {
			report, entries, ok := timeBlocks(s, h, columns, FormatCompact)
			entries = dedupeMatrixStreams(entries)
			report.Parsed = len(entries)
			return report, entries, ok
		}
	}
	return SheetReport{}, nil, false
}

// dedupeMatrixStreams joins only rows whose scheduling and teaching fields are
// identical and whose audience groups are disjoint. Uncertain rows stay apart.
func dedupeMatrixStreams(entries []Entry) []Entry {
	var out []Entry
	for _, entry := range entries {
		entry.Audience = entryAudience(entry)
		entry.Refs = entryRefs(entry)
		merged := false
		for i := range out {
			if !sameMatrixStream(out[i], entry) {
				continue
			}
			out[i].Groups = uniqueNormalized(append(out[i].Groups, entry.Groups...))
			out[i].Audience = uniqueNormalized(append(out[i].Audience, entry.Audience...))
			out[i].Refs = uniqueRefs(append(out[i].Refs, entry.Refs...))
			if len(out[i].Refs) > 0 {
				out[i].Ref = out[i].Refs[0]
			}
			merged = true
			break
		}
		if !merged {
			entry.Groups = uniqueNormalized(entry.Groups)
			entry.Audience = uniqueNormalized(entry.Audience)
			entry.Refs = uniqueRefs(entry.Refs)
			if len(entry.Refs) > 0 {
				entry.Ref = entry.Refs[0]
			}
			out = append(out, entry)
		}
	}
	return out
}

func sameMatrixStream(a, b Entry) bool {
	if reliableKind(a.Kind) == "" || !sameMatrixSlot(a, b) ||
		normalize(a.Discipline) == "" || normalize(a.Discipline) != normalize(b.Discipline) ||
		reliableKind(a.Kind) != reliableKind(b.Kind) || normalize(a.Room) != normalize(b.Room) ||
		!sameTeacherSet(a.Teachers, b.Teachers) {
		return false
	}
	left, right := nameSet(a.Groups), nameSet(b.Groups)
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	for group := range left {
		if _, overlap := right[group]; overlap {
			return false
		}
	}
	return true
}

func sameMatrixSlot(a, b Entry) bool {
	if (a.Date == nil) != (b.Date == nil) {
		return false
	}
	if a.Date != nil && !a.Date.Equal(*b.Date) {
		return false
	}
	if normalize(a.DateLabel) != normalize(b.DateLabel) || normalize(a.WeekLabel) != normalize(b.WeekLabel) ||
		normalize(a.Day) != normalize(b.Day) || a.Period != b.Period || normalize(a.Parity) != normalize(b.Parity) ||
		normalize(a.StartTime) != normalize(b.StartTime) || normalize(a.EndTime) != normalize(b.EndTime) {
		return false
	}
	return a.Date != nil || normalize(a.DateLabel) != "" || (normalize(a.Day) != "" && (a.Period > 0 || normalize(a.StartTime) != ""))
}

func sameTeacherSet(a, b []string) bool {
	left, right := nameSetSlice(a), nameSetSlice(b)
	if len(left) == 0 || len(left) != len(right) {
		return false
	}
	for name, count := range left {
		if right[name] != count {
			return false
		}
	}
	return true
}

func nameSet(names []string) map[string]struct{} {
	out := make(map[string]struct{}, len(names))
	for _, name := range names {
		if key := normalize(name); key != "" {
			out[key] = struct{}{}
		}
	}
	return out
}

func nameSetSlice(names []string) map[string]int {
	out := make(map[string]int, len(names))
	for _, name := range names {
		if key := normalize(name); key != "" {
			out[key]++
		}
	}
	return out
}

func uniqueNormalized(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		key := normalize(name)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, strings.TrimSpace(name))
	}
	return out
}

func entryAudience(entry Entry) []string {
	if len(entry.Audience) > 0 {
		return slices.Clone(entry.Audience)
	}
	return slices.Clone(entry.Groups)
}

func entryRefs(entry Entry) []ttx.Ref {
	if len(entry.Refs) > 0 {
		return slices.Clone(entry.Refs)
	}
	if entry.Ref.Sheet == "" && entry.Ref.Row == 0 && entry.Ref.Col == "" {
		return nil
	}
	return []ttx.Ref{entry.Ref}
}

func uniqueRefs(refs []ttx.Ref) []ttx.Ref {
	seen := make(map[ttx.Ref]struct{}, len(refs))
	out := make([]ttx.Ref, 0, len(refs))
	for _, ref := range refs {
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		out = append(out, ref)
	}
	slices.SortFunc(out, func(a, b ttx.Ref) int {
		if a.Sheet != b.Sheet {
			return strings.Compare(a.Sheet, b.Sheet)
		}
		if a.Row != b.Row {
			return a.Row - b.Row
		}
		return strings.Compare(a.Col, b.Col)
	})
	return out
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
			e := Entry{StartTime: start, EndTime: end, Groups: []string{visible(s, h, c)}, Kind: reliableKind(visible(s, r, c)), Discipline: visible(s, r+1, c), Room: visible(s, r, c+2), Note: visible(s, r, c+3), Ref: ttx.Ref{Sheet: s.Name, Row: r + 1, Col: sheet.ColName(c)}}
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
			e := Entry{Groups: []string{visible(s, h-1, c)}, Day: visible(s, r, 0), Period: period, StartTime: start, EndTime: end, Kind: reliableKind(visible(s, r, c+1)), Discipline: visible(s, r, c), Teachers: splitValues(visible(s, r, c+2)), Room: visible(s, r, c+3), Note: visible(s, r, c+4), Ref: ttx.Ref{Sheet: s.Name, Row: r + 1, Col: sheet.ColName(c)}}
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
