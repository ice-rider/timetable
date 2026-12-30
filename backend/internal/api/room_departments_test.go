package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestRoomDepartmentsSurviveCatalogReplacement(t *testing.T) {
	a := newTestAPI(t)
	for key, name := range map[string]string{"alpha": "Alpha", "beta": "Beta"} {
		a.must(http.StatusOK, http.MethodPut, "/api/departments/"+key, map[string]string{"name": name})
	}
	base := seed.PortableFromDataset(seed.Build(), "Synthetic catalog")
	base.Rooms[0].SourceDepartment = "01-Alpha"
	base.Rooms[1].SourceDepartment = "02"
	base.Rooms[2].SourceDepartment = "03-Beta"
	first := importPortable(t, a, base, "synthetic")
	read := func() []roomDepartmentView {
		var rooms []roomDepartmentView
		a.must(http.StatusOK, http.MethodGet, "/api/room-departments", nil).decode(t, &rooms)
		return rooms
	}
	find := func(rooms []roomDepartmentView, index int) roomDepartmentView {
		portable := base.Rooms[index]
		for _, r := range rooms {
			if r.Name == portable.Name && r.Building == base.Buildings[0].Name {
				return r
			}
		}
		t.Fatalf("room %q not found", portable.Name)
		return roomDepartmentView{}
	}
	rooms := read()
	ra, rb, rc := find(rooms, 0), find(rooms, 1), find(rooms, 2)
	if ra.Confirmed || ra.SourcePrefix != "01" || ra.SuggestedDepartment != "alpha" || rb.SuggestedDepartment != "" || rb.SourcePrefix != "02" {
		t.Fatalf("unexpected suggestions: %+v %+v", ra, rb)
	}
	update := func(ids []int64, keys []string, shared, clearExisting bool) {
		a.must(http.StatusOK, http.MethodPut, "/api/room-departments", roomDepartmentUpdate{RoomIDs: ids, DepartmentKeys: keys, Shared: shared, Clear: clearExisting})
	}
	update([]int64{ra.ID, rc.ID}, []string{"alpha", "beta"}, true, false)
	update([]int64{rb.ID}, []string{"beta"}, false, false)
	base.Rooms[0].SourceDepartment = "07-Beta"
	second := importPortable(t, a, base, "synthetic")
	rooms = read()
	ra, rb, rc = find(rooms, 0), find(rooms, 1), find(rooms, 2)
	if !ra.Confirmed || !ra.SourceChanged || ra.SuggestedDepartment != "beta" ||
		!slices.Equal(ra.DepartmentKeys, []string{"alpha", "beta"}) || !ra.Shared ||
		!rc.Shared || !slices.Equal(rb.DepartmentKeys, []string{"beta"}) {
		t.Fatalf("confirmation did not survive replacement: %+v %+v %+v", ra, rb, rc)
	}
	before, err := a.st.LoadProblemVersion(t.Context(), first.DatasetVersionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, room := range before.Rooms {
		if room.Shared || len(room.DepartmentKeys) > 0 {
			t.Fatal("previous version was changed")
		}
	}
	after, err := a.st.LoadProblemVersion(t.Context(), second.DatasetVersionID)
	if err != nil {
		t.Fatal(err)
	}
	var shared int
	for _, room := range after.Rooms {
		if room.Shared {
			shared++
		}
	}
	if shared != 2 {
		t.Fatalf("shared rooms in replacement snapshot = %d", shared)
	}
	update([]int64{ra.ID, rc.ID}, nil, false, true)
	rooms = read()
	if find(rooms, 0).Confirmed || find(rooms, 2).Confirmed || !find(rooms, 1).Confirmed {
		t.Fatal("clearing a batch affected the wrong rooms")
	}
}
