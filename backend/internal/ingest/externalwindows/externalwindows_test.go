package externalwindows

import (
	"slices"
	"testing"
)

var testPeriods = []Period{
	{Number: 1, Start: "08:30", End: "10:00"},
	{Number: 2, Start: "15:40", End: "17:10"},
	{Number: 3, Start: "17:20", End: "18:50"},
	{Number: 4, Start: "19:00", End: "20:30"},
}

func TestResolveExternalWindows(t *testing.T) {
	blocks, issues, err := Resolve([]string{"teacher"}, []Window{
		{Teacher: "teacher", Day: 2, Start: "17:20", End: "21:00"},
		{Teacher: "teacher", Day: 5, Start: "00:00", End: "23:59"},
	}, testPeriods, 6, 4)
	if err != nil || len(issues) != 0 {
		t.Fatalf("resolve: %v, %v", issues, err)
	}
	for day := range 6 {
		for period := 1; period <= 4; period++ {
			wantBlocked := day != 5 && (day != 2 || period < 3)
			if slices.Contains(blocks, Block{Teacher: "teacher", Day: day, Period: period}) != wantBlocked {
				t.Errorf("unexpected block for day %d, period %d", day, period)
			}
		}
	}
}

func TestResolveRequiresCompletePair(t *testing.T) {
	for _, tt := range []struct{ name, start, end, issue string }{
		{"gap", "10:05", "10:15", "windows_missing"},
		{"partial", "17:30", "18:50", "partial_period_overlap"},
		{"invalid", "five", "18:50", "time_unclear"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			blocks, issues, err := Resolve([]string{"teacher"}, []Window{{Teacher: "teacher", Day: 2, Start: tt.start, End: tt.end}}, testPeriods, 6, 4)
			if err != nil || len(blocks) != 0 || !slices.ContainsFunc(issues, func(issue Issue) bool { return issue.Code == tt.issue }) {
				t.Fatalf("expected blocking finding %s, got %v, %v", tt.issue, issues, err)
			}
		})
	}
}
