package physicaleducation

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestParseCapturesRequestedPeriodAndBadRows(t *testing.T) {
	s := &sheet.Sheet{Name: "Synthetic", MaxRow: 5, MaxCol: 2, Cells: map[sheet.Pos]string{
		{Row: 2, Col: 0}: "Группа", {Row: 2, Col: 2}: "ОФП",
		{Row: 3, Col: 0}: "A", {Row: 3, Col: 2}: "Среда, 9:10 - 10:40 (2 пара)",
		{Row: 4, Col: 0}: "B", {Row: 4, Col: 2}: "Пятница, 10:40 - 9:10 (3 пара)",
		{Row: 5, Col: 2}: "Вторник, 9:10 - 10:40 (2 пара)",
	}}
	rows, issues := Parse(&sheet.Workbook{Sheets: []*sheet.Sheet{s}})
	if len(rows) != 1 || rows[0].Group != "A" || rows[0].Day != domain.Wednesday || rows[0].Period != 2 || rows[0].Row != 4 || rows[0].Start != "09:10" {
		t.Fatalf("rows = %+v", rows)
	}
	if len(issues) != 2 || issues[0].Code != "invalid_time" || issues[0].Row != 5 || issues[1].Code != "missing_group" {
		t.Fatalf("issues = %+v", issues)
	}
}

func TestApplyReplacesPreferencesWithoutTouchingOnlineOrPhysicalRooms(t *testing.T) {
	d := seed.PortableFromDataset(seed.Build(), "Synthetic")
	ordinary := d.CurriculumItems[0].Discipline
	group := d.CurriculumItems[0].Audience[0].Group
	d.CurriculumItems[1].Discipline = ordinary
	d.CurriculumItems[1].LocationKind = string(domain.Online)
	d.CurriculumItems[2].Discipline = "unrelated"
	d.Disciplines = append(d.Disciplines, seed.PortableDiscipline{Key: "unrelated", Name: "Unrelated"})
	d.Rooms[0].Name = DisplayRoom
	result, issues := Apply(d, []string{ordinary}, []Preference{
		{Group: group, Day: domain.Wednesday, Period: 2},
		{Group: "missing", Day: domain.Monday, Period: 1},
	})
	item := result.CurriculumItems[0]
	if len(issues) != 1 || issues[0].Code != "unmatched_group" || item.DisplayRoom != DisplayRoom ||
		item.LocationKind != string(domain.SharedFacility) || len(item.PreferredSlots) != 1 {
		t.Fatalf("ordinary OFP = %+v, issues = %+v", item, issues)
	}
	if result.CurriculumItems[1].LocationKind != string(domain.Online) ||
		result.CurriculumItems[2].LocationKind != string(domain.PhysicalRoom) ||
		result.Rooms[0].Name != DisplayRoom {
		t.Fatal("application changed unrelated locations")
	}
	reloaded, _ := Apply(result, []string{ordinary}, []Preference{{Group: group, Day: domain.Friday, Period: 3}})
	got := reloaded.CurriculumItems[0].PreferredSlots
	if len(got) != 1 || got[0] != (seed.PreferredSlot{Day: "FR", Period: 3}) {
		t.Fatalf("reloaded preferences = %+v", got)
	}
	if _, err := reloaded.ToDataset(); err != nil {
		t.Fatal(err)
	}
}

func TestParseRecognizesFullOFPHeaderAndPreservesDeclaredPeriod(t *testing.T) {
	s := &sheet.Sheet{Name: "Synthetic", MaxRow: 4, MaxCol: 5, Cells: map[sheet.Pos]string{
		{Row: 3, Col: 2}: "Группа",
		{Row: 3, Col: 5}: "Расписание на «Общая\u00a0физическая\nподготовка»",
		{Row: 4, Col: 2}: "A",
		{Row: 4, Col: 5}: "Среда, 9:10 - 10:40 (2 пара)",
	}}
	prefs, issues := Parse(&sheet.Workbook{Sheets: []*sheet.Sheet{s}})
	if len(issues) != 0 || len(prefs) != 1 || prefs[0].Period != 2 || prefs[0].Start != "09:10" || prefs[0].End != "10:40" {
		t.Fatalf("could not read the declared slot and clock interval: prefs=%+v issues=%+v", prefs, issues)
	}
	d := seed.PortableFromDataset(seed.Build(), "Synthetic")
	d.CurriculumItems[0].Audience[0].Group = "A"
	d.Periods = []seed.PortablePeriod{
		{Number: 1, Start: "09:10", End: "10:40"},
		{Number: 2, Start: "10:10", End: "11:40"},
	}
	out, issues := Apply(d, []string{d.CurriculumItems[0].Discipline}, prefs)
	first := out.CurriculumItems[0].PreferredSlots
	if len(issues) != 1 || issues[0].Code != "clock_differs_from_grid" ||
		len(first) != 1 || first[0].Period != 2 {
		t.Fatalf("clock mismatch should warn and retain the indicated pair, not silently substitute a different pair: result=%+v issues=%+v", first, issues)
	}
}
