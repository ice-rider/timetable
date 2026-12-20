package employment

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
)

func TestParseUsesPrimaryPositionAndSeparatesRateStatuses(t *testing.T) {
	s := &sheet.Sheet{Name: "Synthetic", MaxRow: 6, MaxCol: 4, Cells: map[sheet.Pos]string{}}
	for row, values := range [][]string{
		{"ФИО", "Должность", "Должность", "Ставка по основному месту"},
		{"Example A", "Secondary role", "Primary role", "1,0"},
		{"Example B", "Secondary role", "Primary role", "0,5"},
		{"Example C", "Secondary role", "Primary role", "на согласовании"},
		{"Example D", "Secondary role", "Primary role", "декрет"},
		{"Example E", "Secondary role", "Primary role", "уволен"},
	} {
		for col, value := range values {
			s.Cells[sheet.Pos{Row: row, Col: col}] = value
		}
	}
	records, err := Parse(&sheet.Workbook{Sheets: []*sheet.Sheet{s}})
	if err != nil || len(records) != 5 {
		t.Fatalf("records = %+v, err = %v", records, err)
	}
	statuses := []string{"full_time", "part_time", "unresolved_rate", "parental_leave", "dismissed"}
	for i, r := range records {
		if r.Status != statuses[i] || r.PrimaryRole != "Primary role" || r.SecondaryRole != "Secondary role" || r.Row != i+2 {
			t.Fatalf("row %d: %+v", i+2, r)
		}
	}
}

func TestClassifyRoleRequiresExplicitAUPOrUWPLabel(t *testing.T) {
	for _, tc := range []struct {
		role string
		want Category
	}{
		{"Основное место — АУП", CategoryAUP},
		{"подразделение УВП", CategoryUWP},
		{"административно-управленческий персонал", CategoryAUP},
		{"учебно-вспомогательный персонал", CategoryUWP},
		{"Директор", CategoryUnknown},
		{"Инженер", CategoryUnknown},
	} {
		if got := ClassifyRole(tc.role); got != tc.want {
			t.Errorf("ClassifyRole(%q) = %q, want %q", tc.role, got, tc.want)
		}
	}
}

func TestAvailabilityRulesIgnoreRateButRespectInactiveStatuses(t *testing.T) {
	for _, status := range []string{"full_time", "part_time", "unresolved_rate"} {
		rules := AvailabilityRules(Record{Status: status, PrimaryRole: "АУП"}, 1, 6, 7)
		if len(rules) == 0 {
			t.Errorf("status %s produced no availability rules", status)
		}
	}
	for _, status := range []string{"dismissed", "parental_leave"} {
		if rules := AvailabilityRules(Record{Status: status, PrimaryRole: "АУП"}, 1, 6, 7); len(rules) != 0 {
			t.Errorf("inactive status %s produced availability rules: %+v", status, rules)
		}
	}
}
