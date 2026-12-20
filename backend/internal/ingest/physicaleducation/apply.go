package physicaleducation

import (
	"slices"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

// Apply updates only explicitly selected OFP disciplines in a portable dataset.
// A stream's distinct preferred times remain alternatives for the scheduler.
func Apply(dataset seed.PortableDataset, disciplines []string, prefs []Preference) (seed.PortableDataset, []Issue) {
	items := slices.Clone(dataset.CurriculumItems)
	byGroup := make(map[string][]int)
	for i, item := range items {
		if !slices.Contains(disciplines, item.Discipline) || domain.LocationKind(item.LocationKind).Effective() == domain.Online {
			continue
		}
		items[i].PreferredSlots = nil
		items[i].LocationKind = string(domain.SharedFacility)
		items[i].DisplayRoom = DisplayRoom
		for _, member := range item.Audience {
			if !slices.Contains(byGroup[member.Group], i) {
				byGroup[member.Group] = append(byGroup[member.Group], i)
			}
		}
	}
	periods := make(map[int]seed.PortablePeriod, len(dataset.Periods))
	for _, period := range dataset.Periods {
		periods[period.Number] = period
	}
	var issues []Issue
	for _, p := range prefs {
		index, found := byGroup[strings.TrimSpace(p.Group)]
		if !found {
			issues = append(issues, Issue{p.Sheet, p.Row, "unmatched_group"})
			continue
		}
		if uint8(p.Day) >= uint8(dataset.TimeGrid.Days) || int(p.Period) > dataset.TimeGrid.PeriodsPerDay {
			issues = append(issues, Issue{p.Sheet, p.Row, "outside_time_grid"})
			continue
		}
		if period, ok := periods[int(p.Period)]; ok && p.Start != "" && (p.Start != period.Start || p.End != period.End) {
			issues = append(issues, Issue{p.Sheet, p.Row, "clock_differs_from_grid"})
		}
		for _, i := range index {
			item := &items[i]
			slot := seed.PreferredSlot{Day: p.Day.String(), Period: p.Period}
			if !slices.Contains(item.PreferredSlots, slot) {
				item.PreferredSlots = append(item.PreferredSlots, slot)
			}
		}
	}
	dataset.CurriculumItems = items
	return dataset, issues
}
