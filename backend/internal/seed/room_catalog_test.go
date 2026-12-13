package seed

import (
	"strings"
	"testing"

	roomingest "github.com/istu-pro-dev/timetable/backend/internal/ingest/rooms"
)

func TestPortableRoomsMapsTypesBuildingsAndEquipment(t *testing.T) {
	a, b := 32, 18
	result := roomingest.Result{Rooms: []roomingest.Room{
		{Sheet: "rooms", Row: 2, Building: "North", Number: "101", Type: "Лекционная", Capacity: &a, Equipment: "Проектор; Доска, USB-C\n проектор", Eligible: true},
		{Sheet: "rooms", Row: 3, Building: "South", Number: "101", Type: "Лекционная", Capacity: &b, Eligible: true},
		{Sheet: "rooms", Row: 4, Building: "North", Number: "102", Type: "Лаборатория", Capacity: &b, Eligible: false},
	}}
	got, err := PortableRooms(result,
		map[string]string{"North": "building-n", "South": "building-s"},
		map[string]string{"Лекционная": "lecture", "Лаборатория": "lab"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d portable rooms, want 2 eligible rows", len(got))
	}
	if got[0].Building != "building-n" || got[1].Building != "building-s" || got[0].Name != got[1].Name {
		t.Fatalf("building references or source room numbers were not preserved: %+v", got)
	}
	if got[0].Key == got[1].Key {
		t.Fatalf("room keys collided across buildings: %q", got[0].Key)
	}
	if got[0].Type != "lecture" || got[0].Capacity != a {
		t.Fatalf("type or capacity mapping = %+v", got[0])
	}
	wantEquipment := []string{"проектор", "доска", "usb-c"}
	if strings.Join(got[0].Equipment, ",") != strings.Join(wantEquipment, ",") {
		t.Fatalf("equipment = %v, want %v", got[0].Equipment, wantEquipment)
	}
	if got[1].Equipment != nil {
		t.Fatalf("empty source equipment should map to nil, got %v", got[1].Equipment)
	}
}

func TestPortableRoomsReturnsAllMappingErrorsWithoutPartialResult(t *testing.T) {
	capacity := 25
	result := roomingest.Result{Rooms: []roomingest.Room{
		{Sheet: "rooms", Row: 5, Building: "Unmapped building", Number: "301", Type: "Лекционная", Capacity: &capacity, Eligible: true},
		{Sheet: "rooms", Row: 6, Building: "North", Number: "302", Type: "Unmapped type", Capacity: &capacity, Eligible: true},
		{Sheet: "rooms", Row: 7, Building: "Also unmapped", Number: "303", Type: "Also unmapped", Capacity: &capacity, Eligible: true},
	}}
	got, err := PortableRooms(result, map[string]string{"North": "building-n"}, map[string]string{"Лекционная": "lecture"})
	if err == nil {
		t.Fatal("expected missing mapping errors")
	}
	if got != nil {
		t.Fatalf("partial conversion returned despite errors: %+v", got)
	}
	for _, want := range []string{"row 5", "row 6", "row 7", "no portable building mapping", "no portable room-type mapping"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not include %q", err, want)
		}
	}
	if strings.Count(err.Error(), "no portable building mapping") != 2 || strings.Count(err.Error(), "no portable room-type mapping") != 2 {
		t.Fatalf("same-row mapping failures were not both reported: %v", err)
	}
}

func TestPortableRoomsDoesNotDropInvalidEligibleRowsSilently(t *testing.T) {
	result := roomingest.Result{Rooms: []roomingest.Room{{
		Sheet: "rooms", Row: 9, Building: "North", Number: "309", Type: "Лекционная", Eligible: true,
	}}}
	got, err := PortableRooms(result, map[string]string{"North": "building-n"}, map[string]string{"Лекционная": "lecture"})
	if err == nil || got != nil || !strings.Contains(err.Error(), "eligible room has invalid number or capacity") {
		t.Fatalf("invalid eligible row conversion = (%v, %v), want explicit error and no partial data", got, err)
	}
}
