package main

import (
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestEmploymentRulesUsePrimaryCategoryAndPreserveManualSlots(t *testing.T) {
	r := reconciliation{
		dataset:  &seed.PortableDataset{TimeGrid: seed.PortableTimeGrid{Days: 6, PeriodsPerDay: 7}},
		calendar: &engine.SemesterConfig{},
		rates:    map[domain.TeacherID]rateInput{},
	}
	ref := sourceRef{Role: "employment", File: "private.xls", Row: 2}
	r.addEmployment(ref, map[string]string{"primary_role": "АУП", "secondary_role": "преподаватель", "rate": "1,0"}, 7)
	r.applyEmploymentRules()
	if len(r.calendar.Rules) != 5 {
		t.Fatalf("rules = %d, want four weekdays plus Friday: %+v", len(r.calendar.Rules), r.calendar.Rules)
	}
	if r.calendar.Rules[0].Teacher != 7 || r.calendar.Rules[0].Allow || !slices.Equal(r.calendar.Rules[0].Days, []string{"MO"}) || !slices.Equal(r.calendar.Rules[0].Periods, []uint8{1, 2, 3, 4, 5}) {
		t.Fatalf("Monday restriction = %+v", r.calendar.Rules[0])
	}
	if r.calendar.Rules[4].Days[0] != "FR" || !slices.Equal(r.calendar.Rules[4].Periods, []uint8{1, 2, 3, 4}) {
		t.Fatalf("Friday restriction = %+v", r.calendar.Rules[4])
	}

	manual := reconciliation{
		dataset:  &seed.PortableDataset{TimeGrid: seed.PortableTimeGrid{Days: 6, PeriodsPerDay: 7}},
		calendar: &engine.SemesterConfig{Rules: []engine.SlotRule{{Teacher: 8, Days: []string{"MO"}, Periods: []uint8{1}, Allow: true}}},
		rates:    map[domain.TeacherID]rateInput{},
	}
	manual.addEmployment(ref, map[string]string{"primary_role": "УВП", "rate": "1,0"}, 8)
	manual.applyEmploymentRules()
	if len(manual.calendar.Rules) != 1 || !manual.calendar.Rules[0].Allow {
		t.Fatalf("employment rules replaced manual rule: %+v", manual.calendar.Rules)
	}
}

func TestEmploymentPartTimeAndUnknownRoleDoNotGetWindows(t *testing.T) {
	r := reconciliation{
		dataset:  &seed.PortableDataset{TimeGrid: seed.PortableTimeGrid{Days: 6, PeriodsPerDay: 7}},
		calendar: &engine.SemesterConfig{},
		rates:    map[domain.TeacherID]rateInput{},
	}
	ref := sourceRef{Role: "employment", File: "private.xls", Row: 3}
	r.addEmployment(ref, map[string]string{"primary_role": "неизвестная должность", "rate": "0,5"}, 4)
	r.addEmployment(ref, map[string]string{"primary_role": "исследователь", "rate": "1,0"}, 5)
	r.applyEmploymentRules()
	if !slices.Contains(r.calendar.PartTime, domain.TeacherID(4)) || len(r.calendar.Rules) != 0 {
		t.Fatalf("part-time/windows = %v / %+v", r.calendar.PartTime, r.calendar.Rules)
	}
	if len(r.issues) != 1 || r.issues[0].Code != "employment_role_review" {
		t.Fatalf("issues = %+v", r.issues)
	}
}
