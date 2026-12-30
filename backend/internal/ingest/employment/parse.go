// Package employment reads primary employment records for reviewed availability rules.
package employment

import (
	"errors"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

// Record captures both positions from one employment row, with the rate and status of the primary position.
type Record struct {
	Sheet         string
	Row           int
	Teacher       string
	PrimaryRole   string
	SecondaryRole string
	Category      Category
	Rate          float64
	Status        string
}

// Category classifies a primary position for the purpose of teacher availability.
type Category string

// Employment categories distinguish administrative and support staff from unclassified roles.
const (
	CategoryUnknown Category = ""
	CategoryAUP     Category = "aup"
	CategoryUWP     Category = "uwp"
)

// ClassifyRole recognizes only an explicit category marker; ordinary job titles
// remain unresolved until a reviewer maps them.
func ClassifyRole(role string) Category {
	normalized := strings.ToLower(domain.NormalizeDepartmentAlias(role))
	if normalized == "ауп" || normalized == "aup" {
		return CategoryAUP
	}
	if normalized == "увп" || normalized == "uwp" {
		return CategoryUWP
	}
	for _, token := range strings.FieldsFunc(normalized, func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == '/' || r == '.'
	}) {
		switch token {
		case "ауп":
			return CategoryAUP
		case "увп":
			return CategoryUWP
		}
	}
	if strings.Contains(normalized, "административно-управленческий персонал") {
		return CategoryAUP
	}
	if strings.Contains(normalized, "учебно-вспомогательный персонал") {
		return CategoryUWP
	}
	return CategoryUnknown
}

// ParseRate separates active full-time and part-time records from statuses that
// need review. Comma decimals from the Russian XLS export are accepted.
func ParseRate(value string) (float64, string) { return parseRate(value) }

// AvailabilityRules returns denied slots outside the agreed primary-role windows.
// Employment rate is intentionally irrelevant to timetable availability; only the
// primary role and an explicitly inactive status affect whether rules can be derived.
func AvailabilityRules(record Record, teacher domain.TeacherID, days, periods uint8) []engine.SlotRule {
	category := ClassifyRole(record.PrimaryRole)
	if record.Category != CategoryUnknown {
		category = record.Category
	}
	if record.Status == "dismissed" || record.Status == "parental_leave" || teacher == 0 || category == CategoryUnknown || days == 0 || periods == 0 {
		return nil
	}
	var rules []engine.SlotRule
	for day := domain.Day(0); day < domain.Day(days); day++ {
		var denied []uint8
		for period := uint8(1); period <= periods; period++ {
			allowed := period <= 7 && (day <= domain.Thursday && period >= 6 || day == domain.Friday && period >= 5 || day == domain.Saturday)
			if !allowed {
				denied = append(denied, period)
			}
		}
		if len(denied) > 0 {
			rules = append(rules, engine.SlotRule{Teacher: teacher, Days: []string{day.String()}, Periods: denied})
		}
	}
	return rules
}

// Parse reads employment rows, deriving each category from the primary position rather than the secondary one.
func Parse(wb *sheet.Workbook) ([]Record, error) {
	var result []Record
	for _, s := range wb.Sheets {
		for i := 0; i <= min(s.MaxRow, 29); i++ {
			name, rate := -1, -1
			var roles []int
			for col := 0; col <= s.MaxCol; col++ {
				header := domain.NormalizeDepartmentAlias(s.At(sheet.Pos{Row: i, Col: col}))
				if strings.Contains(header, "фио") || strings.Contains(header, "ф.и.о") {
					name = col
				}
				if strings.Contains(header, "должност") {
					roles = append(roles, col)
				}
				if strings.Contains(header, "ставк") && strings.Contains(header, "основн") {
					rate = col
				}
			}
			// The export places the secondary job first and the primary position next to its rate.
			if name < 0 || len(roles) != 2 || rate <= roles[1] {
				continue
			}
			for row := i + 1; row <= s.MaxRow; row++ {
				cell := func(col int) string { return strings.TrimSpace(s.At(sheet.Pos{Row: row, Col: col})) }
				r := Record{Sheet: s.Name, Row: row + 1, Teacher: cell(name), PrimaryRole: cell(roles[1]), SecondaryRole: cell(roles[0])}
				r.Category = ClassifyRole(r.PrimaryRole)
				value := cell(rate)
				if r.Teacher == "" && r.PrimaryRole == "" && r.SecondaryRole == "" && value == "" {
					continue
				}
				r.Rate, r.Status = parseRate(value)
				result = append(result, r)
			}
			break
		}
	}
	if len(result) == 0 {
		return nil, errors.New("workbook has no employment records")
	}
	return result, nil
}

func parseRate(value string) (float64, string) {
	normalized := domain.NormalizeDepartmentAlias(value)
	switch {
	case strings.Contains(normalized, "увол"):
		return 0, "dismissed"
	case strings.Contains(normalized, "декрет") || strings.Contains(normalized, "отпуск по уходу"):
		return 0, "parental_leave"
	}
	rate, err := strconv.ParseFloat(strings.ReplaceAll(normalized, ",", "."), 64)
	switch {
	case err != nil || !(rate > 0 && rate <= 1):
		return 0, "unresolved_rate"
	case rate == 1:
		return rate, "full_time"
	default:
		return rate, "part_time"
	}
}
