package councils

import (
	"errors"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

// Member pairs a teacher with one council and identifies the workbook row that named them.
type Member struct {
	Sheet   string
	Row     int
	Teacher string
	Council string
}

// Members reads the council membership workbook, retaining physical row numbers.
func Members(wb *sheet.Workbook) ([]Member, error) {
	var out []Member
	for _, s := range wb.Sheets {
		for row := 0; row <= min(s.MaxRow, 29); row++ {
			teacher, council := -1, -1
			for col := 0; col <= s.MaxCol; col++ {
				label := domain.NormalizeDepartmentAlias(s.At(sheet.Pos{Row: row, Col: col}))
				if strings.Contains(label, "фио") || strings.Contains(label, "ф.и.о") || label == "преподаватель" {
					teacher = col
				}
				if strings.Contains(label, "совет") {
					council = col
				}
			}
			if teacher < 0 || council < 0 {
				continue
			}
			for n := row + 1; n <= s.MaxRow; n++ {
				name := strings.TrimSpace(s.At(sheet.Pos{Row: n, Col: teacher}))
				group := strings.TrimSpace(s.At(sheet.Pos{Row: n, Col: council}))
				if name != "" || group != "" {
					for _, membership := range strings.Split(group, ",") {
						out = append(out, Member{Sheet: s.Name, Row: n + 1, Teacher: name, Council: strings.TrimSpace(membership)})
					}
				}
			}
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("workbook has no council membership rows")
	}
	return out, nil
}
