package seed_test

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

func TestExternalPEActivatedAndRestoredWithExactClock(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	portable := seed.PortableFromDataset(seed.Build(), "OFP fixture")
	v := seed.PortableExternalPE{
		SourceID: "ofp-test:row-5", Sheet: "Synthetic", SourceRow: 5, Group: portable.Groups[0].Key,
		Day: int(domain.Wednesday), DeclaredPeriod: 3, StartMinute: 740, EndMinute: 830, Weeks: []int{2},
	}
	portable.ExternalPE = []seed.PortableExternalPE{v}
	first, err := seed.StageVersion(ctx, s, seed.Actor, "sample", portable)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ActivateVersion(ctx, s, seed.Actor, first); err != nil {
		t.Fatal(err)
	}
	p, _, err := s.LoadActiveProblem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.ExternalPE) != 1 || p.ExternalPE[0].StartMinute != 740 || p.ExternalPE[0].EndMinute != 830 ||
		p.ExternalPE[0].Weeks != 2 || p.ExternalPE[0].SourceRow != 5 || len(p.ExternalPE[0].Teachers) != 0 ||
		len(p.PeriodTimes) != len(portable.Periods) {
		t.Fatalf("active projection lost exact times or evidence: %+v", p.ExternalPE)
	}
	portable.ExternalPE = nil
	second, err := seed.StageVersion(ctx, s, seed.Actor, "sample", portable)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ActivateVersion(ctx, s, seed.Actor, second); err != nil {
		t.Fatal(err)
	}
	p, _, err = s.LoadActiveProblem(ctx)
	if err != nil || len(p.ExternalPE) != 0 {
		t.Fatalf("new version inherited old external blocks: %v", err)
	}
	raw, err := seed.ReadPortableVersion(ctx, s, first)
	if err != nil || len(raw.ExternalPE) != 1 || raw.ExternalPE[0].SourceID != v.SourceID || raw.ExternalPE[0].StartMinute != 740 {
		t.Fatalf("retired portable version lost source evidence: %v", err)
	}
	p, err = s.LoadProblemVersion(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.ExternalPE) != 1 || p.ExternalPE[0].EndMinute != 830 {
		t.Fatal("archived problem lost its original external session")
	}
}
