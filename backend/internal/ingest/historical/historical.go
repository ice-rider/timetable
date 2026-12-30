// Package historical inspects archived timetable sheets without coercing dated
// observations into the weekly TTX recurrence model.
package historical

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/tandem"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/ttx"
)

// Format identifies the timetable layout detected in an archived worksheet.
type Format string

// Worksheet formats distinguish dated, compact, IE and weekly layouts from unrecognized sheets.
const (
	FormatDated   Format = "dated"
	FormatCompact Format = "compact"
	FormatIE      Format = "ie"
	FormatWeekly  Format = "weekly_tandem"
	FormatUnknown Format = "unknown"
)

// SheetStatus indicates whether a worksheet was parsed, skipped, or left for review.
type SheetStatus string

// Sheet statuses distinguish parsed sheets from those skipped or requiring manual review.
const (
	StatusParsed  SheetStatus = "parsed"
	StatusReview  SheetStatus = "review"
	StatusSkipped SheetStatus = "skipped"
)

// Entry is an observed historical lesson. Date is independent of Parity: a
// dated lesson can optionally carry a parity label, but is never expanded into
// a weekly recurrence.
type Entry struct {
	DateLabel  string     `json:"date_label,omitempty"`
	WeekLabel  string     `json:"week_label,omitempty"`
	Date       *time.Time `json:"date,omitempty"`
	Parity     string     `json:"parity,omitempty"`
	Day        string     `json:"day,omitempty"`
	Period     int        `json:"period,omitempty"`
	StartTime  string     `json:"start_time,omitempty"`
	EndTime    string     `json:"end_time,omitempty"`
	Groups     []string   `json:"groups,omitempty"`
	Audience   []string   `json:"audience,omitempty"`
	Discipline string     `json:"discipline,omitempty"`
	Kind       string     `json:"kind,omitempty"`
	Teachers   []string   `json:"teachers,omitempty"`
	Room       string     `json:"room,omitempty"`
	Note       string     `json:"note,omitempty"`
	Exceptions []string   `json:"exceptions,omitempty"`
	Ref        ttx.Ref    `json:"ref"`
	Refs       []ttx.Ref  `json:"refs,omitempty"`
}

// SheetReport records the detected layout, parsing counts, and ambiguities for one worksheet.
type SheetReport struct {
	Sheet       string      `json:"sheet"`
	Format      Format      `json:"format"`
	Status      SheetStatus `json:"status"`
	Parsed      int         `json:"parsed"`
	Skipped     int         `json:"skipped"`
	Ambiguities []string    `json:"ambiguities,omitempty"`
}

// Result collects historical lessons alongside the inspection report for each worksheet.
type Result struct {
	Entries []Entry       `json:"entries,omitempty"`
	Sheets  []SheetReport `json:"sheets"`
}

// Inspect classifies each worksheet from its structure and returns a report
// for every sheet, including sheets left for manual reconciliation.
func Inspect(wb *sheet.Workbook) Result {
	var result Result
	if wb == nil {
		return result
	}
	for _, s := range wb.Sheets {
		report, entries := inspectSheet(s)
		result.Sheets = append(result.Sheets, report)
		result.Entries = append(result.Entries, entries...)
	}
	return result
}

type columns struct{ date, day, period, group, discipline, teacher, room, parity, note, exception, kind int }

func emptyColumns() columns { return columns{-1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1} }

func inspectSheet(s *sheet.Sheet) (SheetReport, []Entry) {
	r := SheetReport{Format: FormatUnknown, Status: StatusReview}
	if s == nil {
		r.Ambiguities = []string{"лист отсутствует"}
		return r, nil
	}
	r.Sheet = s.Name
	if len(s.Cells) == 0 {
		r.Ambiguities = []string{"пустой лист"}
		return r, nil
	}
	if report, entries, ok := matrixEntries(s); ok {
		return report, entries
	}
	if tandem.Detect(&sheet.Workbook{Sheets: []*sheet.Sheet{s}}) {
		b, err := tandem.Convert(&sheet.Workbook{Sheets: []*sheet.Sheet{s}}, s.Name, nil)
		if err != nil {
			r.Format, r.Status = FormatWeekly, StatusReview
			r.Ambiguities = []string{"недельный лист распознан, но блоки требуют сверки"}
			return r, nil
		}
		r.Format, r.Status, r.Parsed = FormatWeekly, StatusParsed, len(b.Lessons)
		var entries []Entry
		for _, lesson := range b.Lessons {
			groups := make([]string, 0, len(lesson.Audience))
			audience := make([]string, 0, len(lesson.Audience))
			for _, member := range lesson.Audience {
				groups = append(groups, member.Group)
				label := member.Group
				if member.Subgroup != nil {
					label = fmt.Sprintf("%s/%s/%d", member.Group, member.Division, *member.Subgroup)
				}
				audience = append(audience, label)
			}
			entries = append(entries, Entry{Parity: lesson.Parity, Day: lesson.Day, Period: lesson.Period, Groups: groups, Audience: audience, Discipline: lesson.Discipline, Kind: reliableKind(lesson.LessonType), Teachers: slices.Clone(lesson.Teachers), Room: lesson.Room, Note: lesson.Note, Ref: firstRef(lesson.Refs), Refs: slices.Clone(lesson.Refs)})
		}
		for _, issue := range b.Issues {
			r.Ambiguities = append(r.Ambiguities, issue.Message)
		}
		return r, entries
	}
	hdr, cols, confidence := findHeader(s)
	if hdr < 0 || confidence < 4 || cols.group < 0 || cols.discipline < 0 || cols.period < 0 || (cols.date < 0 && cols.day < 0) {
		r.Status = StatusReview
		r.Ambiguities = []string{"структура листа не распознана; требуется сверка"}
		return r, nil
	}
	r.Format = classify(s, hdr, cols)
	if r.Format == FormatUnknown {
		r.Status = StatusReview
		r.Ambiguities = []string{"структурные признаки формата неоднозначны; требуется сверка"}
		return r, nil
	}
	entries := parseRows(s, hdr, cols, &r)
	if len(entries) == 0 {
		r.Status = StatusReview
		r.Ambiguities = append(r.Ambiguities, "нет распознанных строк занятий")
		return r, nil
	}
	r.Parsed = len(entries)
	r.Status = StatusParsed
	return r, entries
}

func findHeader(s *sheet.Sheet) (int, columns, int) {
	bestRow, bestScore, best := -1, 0, emptyColumns()
	for row := 0; row <= s.MaxRow; row++ {
		c := emptyColumns()
		for col := 0; col <= s.MaxCol; col++ {
			v := normalize(s.At(sheet.Pos{Row: row, Col: col}))
			switch {
			case has(v, "дата", "число") && c.date < 0:
				c.date = col
			case has(v, "день", "день недели") && c.day < 0:
				c.day = col
			case has(v, "вид занятия", "тип занятия", "вид пары") && c.kind < 0:
				c.kind = col
			case has(v, "пара", "время", "№ пары", "номер пары") && c.period < 0:
				c.period = col
			case has(v, "группа", "группы", "поток") && c.group < 0:
				c.group = col
			case has(v, "дисциплина", "предмет", "наименование") && c.discipline < 0:
				c.discipline = col
			case has(v, "преподаватель", "преподаватели", "профессор") && c.teacher < 0:
				c.teacher = col
			case has(v, "аудитория", "ауд.", "кабинет", "место") && c.room < 0:
				c.room = col
			case has(v, "чётность", "четность", "неделя") && c.parity < 0:
				c.parity = col
			case has(v, "примечание", "примечания", "комментарий") && c.note < 0:
				c.note = col
			case has(v, "исключение", "исключения", "пропуск") && c.exception < 0:
				c.exception = col
			}
		}
		score := 0
		for _, col := range []int{c.date, c.day, c.period, c.group, c.discipline, c.teacher, c.room, c.parity, c.note, c.exception, c.kind} {
			if col >= 0 {
				score++
			}
		}
		if score > bestScore {
			bestRow, bestScore, best = row, score, c
		}
	}
	return bestRow, best, bestScore
}

func classify(s *sheet.Sheet, hdr int, c columns) Format {
	// A single title/header cannot identify a format. Require several dated data
	// rows and either merge structure or a repeated numbered-period pattern.
	dates, numberedPeriods := 0, 0
	for row := hdr + 1; row <= s.MaxRow; row++ {
		if c.date >= 0 && parseDate(s.At(sheet.Pos{Row: row, Col: c.date})) != nil {
			dates++
		}
		if c.period >= 0 && parsePeriod(s.At(sheet.Pos{Row: row, Col: c.period})) > 0 {
			numberedPeriods++
		}
	}
	mergeCount := 0
	for _, m := range s.Merges {
		if m.To.Row > m.From.Row || m.To.Col > m.From.Col {
			mergeCount++
		}
	}
	if numberedPeriods >= 2 && c.date < 0 && c.day >= 0 {
		return FormatIE
	}
	if dates >= 2 && c.date >= 0 && c.day >= 0 && c.period >= 0 {
		return FormatDated
	}
	if dates >= 2 && mergeCount > 0 && c.date >= 0 && c.period >= 0 {
		return FormatCompact
	}
	return FormatUnknown
}

func parseRows(s *sheet.Sheet, hdr int, c columns, report *SheetReport) []Entry {
	var entries []Entry
	for row := hdr + 1; row <= s.MaxRow; row++ {
		dateText := visible(s, row, c.date)
		date := parseDate(dateText)
		if c.date >= 0 && strings.TrimSpace(dateText) != "" && date == nil {
			continue
		}
		if c.date >= 0 && date == nil {
			continue
		}
		periodText := visible(s, row, c.period)
		period := parsePeriod(periodText)
		startTime, endTime := parseTime(periodText)
		group := strings.TrimSpace(visible(s, row, c.group))
		discipline := strings.TrimSpace(visible(s, row, c.discipline))
		if group == "" && discipline == "" && periodText == "" {
			continue
		}
		if group == "" || discipline == "" || (period == 0 && startTime == "") {
			report.Skipped++
			report.Ambiguities = append(report.Ambiguities, fmt.Sprintf("строка %d: неполная запись", row+1))
			continue
		}
		parity := normalize(visible(s, row, c.parity))
		switch parity {
		case "чётная", "четная":
			parity = "even"
		case "нечётная", "нечетная":
			parity = "odd"
		}
		if parity != "" && parity != "odd" && parity != "even" && parity != "чётная" && parity != "четная" && parity != "нечётная" && parity != "нечетная" {
			report.Ambiguities = append(report.Ambiguities, fmt.Sprintf("строка %d: неоднозначная чётность", row+1))
			parity = ""
		}
		day := strings.ToLower(strings.TrimSpace(visible(s, row, c.day)))
		groupParts, subjectParts := splitParallel(group), splitParallel(discipline)
		teachers := splitValues(visible(s, row, c.teacher))
		base := Entry{Date: date, Parity: parity, Day: day, Period: period, StartTime: startTime, EndTime: endTime, Teachers: teachers, Room: strings.TrimSpace(visible(s, row, c.room)), Kind: reliableKind(visible(s, row, c.kind)), Note: strings.TrimSpace(visible(s, row, c.note)), Exceptions: splitValues(visible(s, row, c.exception)), Ref: ttx.Ref{Sheet: s.Name, Row: row + 1, Col: sheet.ColName(c.group)}}
		switch {
		case len(groupParts) > 1 && len(subjectParts) == len(groupParts):
			for i := range groupParts {
				entry := base
				entry.Groups = splitValues(groupParts[i])
				entry.Discipline = subjectParts[i]
				if len(teachers) == len(groupParts) {
					entry.Teachers = splitValues(teachers[i])
				}
				entries = append(entries, entry)
			}
		case len(groupParts) > 1 && len(subjectParts) == 1:
			base.Groups, base.Discipline = groupParts, subjectParts[0]
			entries = append(entries, base)
		case len(subjectParts) > 1 && len(groupParts) == 1:
			report.Skipped++
			report.Ambiguities = append(report.Ambiguities, fmt.Sprintf("строка %d: параллельные дисциплины без однозначного разделения групп", row+1))
		default:
			base.Groups, base.Discipline = groupParts, subjectParts[0]
			entries = append(entries, base)
		}
	}
	return entries
}

// reliableKind only forwards lesson types that match the curriculum's
// supported kinds. Unknown or broad labels remain unresolved for review.
func reliableKind(raw string) string {
	switch normalize(raw) {
	case "lecture", "лекция", "лекции":
		return "lecture"
	case "seminar", "practice", "practical", "практика", "практические занятия", "семинар":
		return "seminar"
	case "lab", "laboratory", "лабораторная", "лабораторные занятия":
		return "lab"
	default:
		return ""
	}
}

func firstRef(refs []ttx.Ref) ttx.Ref {
	if len(refs) == 0 {
		return ttx.Ref{}
	}
	return refs[0]
}

func visible(s *sheet.Sheet, row, col int) string {
	if col < 0 {
		return ""
	}
	return s.At(sheet.Pos{Row: row, Col: col})
}

var dateLayouts = []string{"02.01.2006", "2.1.2006", "02/01/2006", "2006-01-02", "02-01-2006"}

func parseDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range dateLayouts {
		if d, err := time.Parse(layout, s); err == nil {
			return &d
		}
	}
	return nil
}

var periodPattern = regexp.MustCompile(`(?i)^(?:пара\s*)?(?:№\s*)?(\d{1,2})(?:\s*пара)?$`)

func parsePeriod(s string) int {
	m := periodPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	var n int
	_, _ = fmt.Sscanf(m[1], "%d", &n)
	if n < 1 || n > 16 {
		return 0
	}
	return n
}

var timePattern = regexp.MustCompile(`^\s*(\d{1,2})\s*[:.-]\s*(\d{2})(?:\s*[-–]\s*(\d{1,2})\s*[:.-]\s*(\d{2}))?\s*$`)

func parseTime(s string) (string, string) {
	m := timePattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", ""
	}
	var startHour, startMinute int
	_, _ = fmt.Sscanf(m[1]+" "+m[2], "%d %d", &startHour, &startMinute)
	if startHour > 23 || startMinute > 59 {
		return "", ""
	}
	start := fmt.Sprintf("%02d:%02d", startHour, startMinute)
	if m[3] == "" {
		return start, ""
	}
	var endHour, endMinute int
	_, _ = fmt.Sscanf(m[3]+" "+m[4], "%d %d", &endHour, &endMinute)
	if endHour > 23 || endMinute > 59 {
		return "", ""
	}
	return start, fmt.Sprintf("%02d:%02d", endHour, endMinute)
}

func splitValues(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return slices.DeleteFunc(parts, func(s string) bool { return s == "" })
}

func splitParallel(s string) []string {
	parts := strings.Split(s, "\n")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return slices.DeleteFunc(parts, func(s string) bool { return s == "" })
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}
func has(s string, options ...string) bool {
	for _, option := range options {
		if s == option || strings.HasPrefix(s, option+" ") {
			return true
		}
	}
	return false
}
