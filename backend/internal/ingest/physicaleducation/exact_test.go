package physicaleducation

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestExactSourceKeepsOffGridMinutesAndNoInventedAttendance(t *testing.T) {
	d := seed.PortableFromDataset(seed.Build(), "Synthetic")
	it := d.CurriculumItems[0]
	pr := Preference{Sheet: "Source", Row: 5, Group: it.Audience[0].Group, Day: domain.Wednesday, Period: 3, Start: "12:20", End: "13:50"}
	d.Periods[2].Start = "11:50"
	d.Periods[2].End = "13:20"
	out, issues := Exact(d, []string{it.Discipline}, []Preference{pr})
	if len(out.ExternalPE) != 1 || out.ExternalPE[0].StartMinute != 740 || out.ExternalPE[0].EndMinute != 830 ||
		out.ExternalPE[0].DeclaredPeriod != 3 || out.ExternalPE[0].SourceRow != 5 || out.ExternalPE[0].Part != 0 ||
		len(out.ExternalPE[0].Weeks) != 0 || len(out.ExternalPE[0].Teachers) != 0 {
		t.Fatalf("unexpected source event: %+v", out.ExternalPE)
	}
	if !slices.EqualFunc(issues, []string{"clock_differs_from_grid", "weekly_recurrence_unconfirmed"}, func(got Issue, want string) bool { return got.Code == want }) {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if out.CurriculumItems[0].LocationKind != it.LocationKind || out.CurriculumItems[0].DisplayRoom != it.DisplayRoom ||
		!slices.Equal(out.CurriculumItems[0].PreferredSlots, it.PreferredSlots) {
		t.Fatal("source import must not silently rewrite the ordinary curriculum")
	}
	resolved, err := out.ToDataset()
	if err != nil || len(resolved.ExternalPE) != 1 || resolved.ExternalPE[0].Weeks != 0 {
		t.Fatalf("portable reference validation failed: %v", err)
	}
	round := seed.PortableFromDataset(resolved, "Synthetic")
	if len(round.ExternalPE) != 1 || round.ExternalPE[0].SourceID != out.ExternalPE[0].SourceID || round.ExternalPE[0].Group != pr.Group {
		t.Fatalf("exact event did not survive portable round trip: %+v", round.ExternalPE)
	}
}

func TestExactConflictingRowsRequireReviewInsteadOfChoosingOne(t *testing.T) {
	d := seed.PortableFromDataset(seed.Build(), "Synthetic")
	it := d.CurriculumItems[0]
	pr := Preference{Sheet: "Source", Row: 5, Group: it.Audience[0].Group, Day: domain.Wednesday, Period: 3, Start: "12:20", End: "13:50"}
	other := pr
	other.Row, other.Day = 6, domain.Friday
	out, issues := Exact(d, []string{it.Discipline}, []Preference{pr, other})
	if len(out.ExternalPE) != 0 || len(issues) != 2 || issues[0].Code != "ambiguous_attendance" || issues[1].Code != "ambiguous_attendance" {
		t.Fatalf("unexpected narrowing or silent overwrite: %+v %+v", out.ExternalPE, issues)
	}
}

func TestExactPreviewDoesNotOfferPartialReplacement(t *testing.T) {
	d := seed.PortableFromDataset(seed.Build(), "Synthetic")
	it := d.CurriculumItems[0]
	old := seed.PortableExternalPE{SourceID: "ofp-workbook:old", Group: it.Audience[0].Group}
	d.ExternalPE = []seed.PortableExternalPE{old}
	valid := Preference{Sheet: "Source", Row: 5, Group: it.Audience[0].Group, Day: domain.Wednesday, Period: 3, Start: "12:20", End: "13:50"}
	res := PreviewExact(d, []string{it.Discipline}, []Preference{valid}, []Issue{{Sheet: "Source", Row: 6, Code: "invalid_time"}})
	if res.CanReplace || len(res.PreviewExternalPE) != 1 || res.PreviewExternalPE[0].SourceRow != 5 ||
		len(res.Dataset.ExternalPE) != 1 || res.Dataset.ExternalPE[0].SourceID != old.SourceID {
		t.Fatalf("partial workbook may not replace its predecessor: %+v", res)
	}
	res = PreviewExact(d, []string{it.Discipline}, []Preference{valid}, nil)
	if !res.CanReplace || len(res.Dataset.ExternalPE) != 1 || res.Dataset.ExternalPE[0].SourceID == old.SourceID {
		t.Fatalf("valid exact workbook ought to replace older source projection: %+v", res)
	}
}

func TestOrdinaryOFPAutoDetectionAndSourceWithoutCurriculum(t *testing.T) {
	d := seed.PortableFromDataset(seed.Build(), "Synthetic")
	d.Disciplines = append(d.Disciplines, seed.PortableDiscipline{Key: "ordinary", Name: "  ОБЩАЯ\u00a0физическая подготовка "},
		seed.PortableDiscipline{Key: "not-ordinary", Name: "Методика ОФП"})
	keys := OrdinaryDisciplineKeys(d)
	if !slices.Equal(keys, []string{"ordinary"}) {
		t.Fatalf("unexpected automatic discipline keys: %v", keys)
	}
	pr := Preference{Sheet: "Source", Row: 5, Group: d.Groups[0].Key, Day: domain.Wednesday, Period: 3, Start: "12:20", End: "13:50"}
	out := PreviewExact(d, keys, []Preference{pr}, nil)
	if !out.CanReplace || len(out.Dataset.ExternalPE) != 1 || !slices.ContainsFunc(out.Issues, func(i Issue) bool { return i.Code == "unmatched_workload" }) {
		t.Fatalf("a verified source remains valid without curriculum credit: %+v", out.Issues)
	}
	pr.Group = "unknown"
	out = PreviewExact(d, keys, []Preference{pr}, nil)
	if out.CanReplace || len(out.PreviewExternalPE) != 0 || len(out.Issues) != 1 || out.Issues[0].Code != "unmatched_group" {
		t.Fatalf("unknown group must block replacement: %+v", out.Issues)
	}
}
