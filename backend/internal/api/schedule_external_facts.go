package api

import (
	"fmt"
	"slices"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
)

// scheduleExternalFact shows an immutable source reservation, not a room
// allocation or a generated curriculum occurrence.
type scheduleExternalFact struct {
	Kind        string   `json:"kind"`
	Day         string   `json:"day"`
	Date        string   `json:"date,omitempty"`
	Start       *int     `json:"start_minute,omitempty"`
	End         *int     `json:"end_minute,omitempty"`
	RoomDisplay string   `json:"room_display,omitempty"`
	GroupIDs    []int64  `json:"group_ids"`
	GroupLabels []string `json:"group_labels"`
	Weeks       []int    `json:"weeks,omitempty"`
	Weekly      bool     `json:"weekly_source,omitempty"`
}

func scheduleExternalFacts(s *engine.Schedule) []scheduleExternalFact {
	if s == nil || s.Semester == nil {
		return nil
	}
	cfg := &s.Semester.Config
	groups := make(map[domain.GroupID]engine.Group, len(s.P.Groups))
	groupWeeks := func(group engine.Group) []int {
		if groupCal, ok := cfg.GroupCalendars[group.CalendarKey]; ok {
			return groupCal.Weeks
		}
		return cfg.Weeks
	}
	var out []scheduleExternalFact
	for _, group := range s.P.Groups {
		groups[group.ID] = group
		if group.VUCDay == "" {
			continue
		}
		out = append(out, scheduleExternalFact{Kind: "vuc", Day: group.VUCDay, GroupIDs: []int64{int64(group.ID)},
			GroupLabels: []string{group.Name}, Weeks: slices.Clone(groupWeeks(group)), Weekly: true})
	}
	for _, event := range cfg.ExternalPE {
		start, end := event.StartMinute, event.EndMinute
		fact := scheduleExternalFact{Kind: "ofp", Day: event.Day.String(), Date: event.Date, Start: &start, End: &end, RoomDisplay: "Зал", Weekly: event.Weeks == 0}
		weekSet := make(map[int]bool)
		for _, m := range event.Audience {
			group, ok := groups[m.Group]
			if !ok {
				continue // a saved earlier layer has only a subset of groups
			}
			id := int64(group.ID)
			if !slices.Contains(fact.GroupIDs, id) {
				fact.GroupIDs = append(fact.GroupIDs, id)
			}
			label := group.Name
			if !m.IsWhole() {
				label = fmt.Sprintf("%s, подгруппа %d (%s)", group.Name, m.Part, m.Division)
			}
			if !slices.Contains(fact.GroupLabels, label) {
				fact.GroupLabels = append(fact.GroupLabels, label)
			}
			for _, w := range groupWeeks(group) {
				if w >= 1 && w <= 52 && (event.Weeks == 0 || event.Weeks&(uint64(1)<<(w-1)) != 0) {
					weekSet[w] = true
				}
			}
		}
		if len(fact.GroupIDs) == 0 {
			continue
		}
		for w := range weekSet {
			fact.Weeks = append(fact.Weeks, w)
		}
		slices.Sort(fact.Weeks)
		out = append(out, fact)
	}
	slices.SortStableFunc(out, func(a, b scheduleExternalFact) int {
		aDay, _ := domain.ParseDay(a.Day)
		bDay, _ := domain.ParseDay(b.Day)
		if aDay != bDay {
			return int(aDay) - int(bDay)
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if a.Start != nil && b.Start != nil && *a.Start != *b.Start {
			return *a.Start - *b.Start
		}
		return strings.Compare(a.GroupLabels[0], b.GroupLabels[0])
	})
	return out
}
