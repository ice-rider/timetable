package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestCouncilReplacementPreservesManualBlocks(t *testing.T) {
	a := newTestAPI(t)
	importPortable(t, a, seed.PortableFromDataset(seed.Build(), "Synthetic"), "synthetic")
	items, err := a.st.ListCurriculumItems(t.Context())
	if err != nil || len(items) == 0 {
		t.Fatalf("fixture: %v", err)
	}
	teacher, err := a.st.GetTeacher(t.Context(), items[0].TeacherID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/teachers/%d/availability", teacher.ID)
	a.must(http.StatusOK, http.MethodPut, path, availability{Entries: []availabilityEntry{}, Dated: []datedAvailability{{Date: "2027-03-10", Period: 1}}})
	put := func(source string, meetings []councilMeeting) []councilFinding {
		var out []councilFinding
		a.must(http.StatusOK, http.MethodPut, "/api/council-availability", councilImport{
			Source: source, From: "2027-03-01", To: "2027-03-31", Meetings: meetings,
		}).decode(t, &out)
		return out
	}
	report := put("first", []councilMeeting{{Teacher: teacher.FullName, Date: "2027-03-17"}, {Teacher: "Missing instructor", Date: "2027-03-17"}})
	if len(report) != 2 || report[0].Slots <= 1 || report[1].Status != "outside_workload" {
		t.Fatalf("report = %+v", report)
	}
	put("second", []councilMeeting{{Teacher: teacher.FullName, Date: "2027-03-24", Periods: []uint8{2}}})
	put("first", []councilMeeting{})
	var got availability
	a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &got)
	if len(got.Dated) != 2 || got.Dated[0].Source != "manual" || got.Dated[1].Source != "council:second" || got.Dated[1].Period != 2 {
		t.Fatalf("remaining blocks = %+v", got.Dated)
	}
}
