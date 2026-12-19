package generation

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/constraints"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

func TestCheckpointCalendarConfigPreservesLegacyTemplate(t *testing.T) {
	p := &engine.Problem{}
	opt := Options{}
	legacy := engine.SemesterConfig{Weeks: []int{1, 2}, FirstCycle: "A"}
	hash, err := inputDigest(p, &legacy, opt)
	if err != nil {
		t.Fatal(err)
	}
	opt.Restore = &SearchState{Input: hash}
	current := legacy
	current.RuleVersion = constraints.Current
	current.TwoWeekTemplate = true
	current.ExactStudyPeriod = true
	result := checkpointCalendarConfig(p, current, opt, true, true)
	if result.TwoWeekTemplate || result.ExactStudyPeriod || result.RuleVersion != 0 {
		t.Fatalf("legacy checkpoint unexpectedly rebuilt with new occurrence shape: %+v", result)
	}
	result = checkpointCalendarConfig(p, current, opt, false, false)
	if !result.TwoWeekTemplate || result.RuleVersion != current.RuleVersion {
		t.Fatalf("explicit new settings were silently overwritten: %+v", result)
	}
}
