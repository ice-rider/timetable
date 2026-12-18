package compiler

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/externalwindows"
)

func TestExternalWindowsAndCouncilBlocksAreBothHard(t *testing.T) {
	periods := []externalwindows.Period{{Number: 1, Start: "15:40", End: "17:10"}, {Number: 2, Start: "17:20", End: "18:50"}}
	blocks, issues, err := externalwindows.Resolve([]string{"T"}, []externalwindows.Window{{Teacher: "T", Day: 2, Start: "17:20", End: "21:00"}, {Teacher: "T", Day: 5, Start: "00:00", End: "23:59"}}, periods, 6, 2)
	if err != nil || len(issues) != 0 {
		t.Fatalf("windows: %v %v", issues, err)
	}
	avail := make([]engine.SlotAvailability, 0, len(blocks))
	for _, block := range blocks {
		avail = append(avail, engine.SlotAvailability{Slot: domain.Slot{Day: domain.Day(block.Day), Period: uint8(block.Period), Parity: domain.EveryWeek}, Status: engine.Unavailable})
	}
	in := engine.Input{Grid: domain.Grid{Days: 6, PeriodsPerDay: 2}, Teachers: []engine.TeacherInput{{ID: 1, Name: "T", Avail: avail, DatedBlocks: []engine.DatedTeacherBlock{{Date: "2027-02-03", Period: 2}}}}, Groups: []engine.Group{{ID: 1, Name: "G", Size: 20, CalendarKey: "spring"}}, Disciplines: []engine.Discipline{{ID: 1, Name: "D"}}, Lessons: []engine.LessonInput{{ID: 1, Item: 1, Discipline: 1, Kind: "lecture", Teacher: 1, SemesterHours: 2, Audience: domain.Audience{domain.WholeGroup(1)}, LocationKind: domain.Online}}}
	p, err := engine.NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg := engine.SemesterConfig{Weeks: []int{1}, FirstCycle: "A", GroupCalendars: map[string]calendar.GroupCalendar{"spring": {Key: "spring", StartDate: "2027-02-01", EndDate: "2027-02-07", Weeks: []int{1}, WeekStarts: map[int]string{1: "2027-02-01"}, FirstCycle: "A", Confirmed: true}}}
	compiled, err := Compile(t.Context(), p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.Tasks) != 1 || len(compiled.Tasks[0].Options) != 2 {
		t.Fatal("expected both Saturday slots only")
	}
	for _, option := range compiled.Tasks[0].Options {
		if option.Assignments[0].Slot.Day != domain.Saturday {
			t.Fatal("external window or dated council block bypassed")
		}
	}
}
