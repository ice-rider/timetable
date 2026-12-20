package physicaleducation

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

// ExactPreview exposes verified candidate blocks but does not offer a changed
// dataset if any unresolved source row would be lost by replacement.
type ExactPreview struct {
	Dataset           seed.PortableDataset      `json:"dataset"`
	Issues            []Issue                   `json:"issues"`
	CanReplace        bool                      `json:"can_replace"`
	PreviewExternalPE []seed.PortableExternalPE `json:"preview_external_pe"`
}

// PreviewExact combines parser and reference validation failures before offering
// to replace the previously imported workbook.
func PreviewExact(original seed.PortableDataset, disciplines []string, prefs []Preference, parseIssues []Issue) ExactPreview {
	candidate, issues := Exact(original, disciplines, prefs)
	all := append(append([]Issue{}, parseIssues...), issues...)
	out := ExactPreview{Dataset: original, Issues: all, CanReplace: len(prefs) > 0, PreviewExternalPE: []seed.PortableExternalPE{}}
	for _, pe := range candidate.ExternalPE {
		if strings.HasPrefix(pe.SourceID, "ofp-workbook:") {
			out.PreviewExternalPE = append(out.PreviewExternalPE, pe)
		}
	}
	for _, issue := range all {
		switch issue.Code {
		case "clock_differs_from_grid", "weekly_recurrence_unconfirmed", "duplicate_attendance", "unmatched_workload":
			// Exact clock remains authoritative, recurrence is provisionally weekly, and only byte-independent duplicates collapsed.
		default:
			out.CanReplace = false
		}
	}
	if out.CanReplace {
		out.Dataset = candidate
	}
	return out
}

// OrdinaryDisciplineKeys selects only the official OFP discipline names.
func OrdinaryDisciplineKeys(dataset seed.PortableDataset) []string {
	var out []string
	for _, discipline := range dataset.Disciplines {
		name := strings.Join(strings.Fields(strings.ToLower(discipline.Name)), " ")
		if name == "офп" || name == "общая физическая подготовка" {
			out = append(out, discipline.Key)
		}
	}
	return out
}

type clockInterval struct {
	day, start, end int
}

// Exact imports authored times as separate external OFP attendance. An individual
// source row establishes one whole group's weekly time; it does not prove any
// additional subgroup split, staff, date, or total curriculum hours.
func Exact(dataset seed.PortableDataset, disciplines []string, prefs []Preference) (seed.PortableDataset, []Issue) {
	groups := make(map[string]bool, len(dataset.Groups))
	for _, group := range dataset.Groups {
		groups[group.Key] = true
	}
	relevant := map[string]bool{}
	for _, item := range dataset.CurriculumItems {
		if slices.Contains(disciplines, item.Discipline) && domain.LocationKind(item.LocationKind).Effective() != domain.Online {
			for _, m := range item.Audience {
				relevant[m.Group] = true
			}
		}
	}
	periods := make(map[int]seed.PortablePeriod, len(dataset.Periods))
	for _, p := range dataset.Periods {
		periods[p.Number] = p
	}
	seen := map[string]clockInterval{}
	conflicting := map[string]bool{}
	for _, p := range prefs {
		g := strings.TrimSpace(p.Group)
		start, end, ok := clockMinutes(p.Start, p.End)
		if !ok {
			continue
		}
		in := clockInterval{int(p.Day), start, end}
		if previous, found := seen[g]; found && previous != in {
			conflicting[g] = true
		}
		seen[g] = in
	}
	// The preview replaces only prior imports in this namespace, not explicitly
	// authored blocks from another source. If no row can be verified, keep it unchanged.
	kept := make([]seed.PortableExternalPE, 0, len(dataset.ExternalPE)+len(prefs))
	for _, old := range dataset.ExternalPE {
		if !strings.HasPrefix(old.SourceID, "ofp-workbook:") {
			kept = append(kept, old)
		}
	}
	written := make(map[string]bool, len(prefs))
	var issues []Issue
	for _, p := range prefs {
		add := func(code string) { issues = append(issues, Issue{p.Sheet, p.Row, code}) }
		g := strings.TrimSpace(p.Group)
		if !groups[g] {
			add("unmatched_group")
			continue
		}
		start, end, ok := clockMinutes(p.Start, p.End)
		if !ok {
			add("invalid_time")
			continue
		}
		if p.Sheet == "" || p.Row < 1 {
			add("missing_source_reference")
			continue
		}
		if int(p.Day) >= dataset.TimeGrid.Days {
			add("outside_time_grid")
			continue
		}
		if conflicting[g] {
			add("ambiguous_attendance")
			continue
		}
		if written[g] {
			add("duplicate_attendance")
			continue
		}
		written[g] = true
		if !relevant[g] {
			add("unmatched_workload")
		}
		if period, found := periods[int(p.Period)]; !found || p.Start != period.Start || p.End != period.End {
			add("clock_differs_from_grid")
		}
		add("weekly_recurrence_unconfirmed")
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", p.Sheet, p.Row)))
		kept = append(kept, seed.PortableExternalPE{
			SourceID: fmt.Sprintf("ofp-workbook:%x", sum[:]), Sheet: p.Sheet, SourceRow: p.Row, Group: g, Day: int(p.Day),
			DeclaredPeriod: int(p.Period), StartMinute: start, EndMinute: end,
		})
	}
	dataset.ExternalPE = kept
	return dataset, issues
}

func clockMinutes(start, end string) (int, int, bool) {
	a, e1 := time.Parse("15:04", start)
	b, e2 := time.Parse("15:04", end)
	return a.Hour()*60 + a.Minute(), b.Hour()*60 + b.Minute(), e1 == nil && e2 == nil && a.Before(b)
}
