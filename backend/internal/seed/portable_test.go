package seed

import (
	"reflect"
	"testing"
)

func TestPortableDatasetRoundTrip(t *testing.T) {
	original := Build()
	portable := PortableFromDataset(original, "demo")
	decoded, err := portable.ToDataset()
	if err != nil {
		t.Fatalf("ToDataset(): %v", err)
	}
	if got, want := decoded.Counts(), original.Counts(); got != want {
		t.Fatalf("round-trip counts = %+v, want %+v", got, want)
	}
	original.Items[0].SemesterHours = portable.CurriculumItems[0].SemesterHours
	if !reflect.DeepEqual(decoded.Items[0], original.Items[0]) {
		t.Fatalf("first curriculum item = %+v, want %+v", decoded.Items[0], original.Items[0])
	}
}

func TestPortableGroupMetadataRoundTripAndNormalization(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic group metadata")
	portable.Groups[0].StudyForm = " full_time "
	portable.Groups[0].EducationLevel = " bachelor "
	portable.Groups[0].Program = "  Программная инженерия  "
	portable.Groups[0].Faculty = "  Факультет ИТ  "
	portable.Groups[0].DepartmentKey = "  dept-7  "
	portable.Groups[0].CalendarKey = "  spring-2027  "
	portable.Groups[0].VUCDay = "MO"
	portable.Groups[0].VUCDayNote = "  Пн (первая смена)  "

	got, err := portable.ToDataset()
	if err != nil {
		t.Fatalf("ToDataset() with synthetic group metadata: %v", err)
	}
	group := got.Groups[0]
	if group.StudyForm != "full_time" || group.EducationLevel != "bachelor" {
		t.Errorf("normalized study metadata = (%q, %q)", group.StudyForm, group.EducationLevel)
	}
	if group.Program != "Программная инженерия" || group.Faculty != "Факультет ИТ" ||
		group.DepartmentKey != "dept-7" || group.CalendarKey != "spring-2027" || group.VUCDay != "MO" || group.VUCDayNote != "Пн (первая смена)" {
		t.Errorf("group metadata was not trimmed: %+v", group)
	}

	encoded := PortableFromDataset(got, "synthetic group metadata round trip")
	if encoded.Groups[0].StudyForm != group.StudyForm || encoded.Groups[0].EducationLevel != group.EducationLevel ||
		encoded.Groups[0].Program != group.Program || encoded.Groups[0].Faculty != group.Faculty ||
		encoded.Groups[0].DepartmentKey != group.DepartmentKey || encoded.Groups[0].CalendarKey != group.CalendarKey ||
		encoded.Groups[0].VUCDay != group.VUCDay || encoded.Groups[0].VUCDayNote != group.VUCDayNote {
		t.Errorf("portable group metadata did not round-trip: %+v", encoded.Groups[0])
	}
}

func TestPortableGroupCourseRange(t *testing.T) {
	for _, course := range []int{-1, 7} {
		portable := PortableFromDataset(Build(), "synthetic invalid course")
		portable.Groups[0].Course = course
		if _, err := portable.ToDataset(); err == nil {
			t.Errorf("ToDataset() accepted course %d", course)
		}
	}
}

func TestPortableTeacherTeamsRoundTrip(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic teacher teams")
	for i := range portable.CurriculumItems {
		item := &portable.CurriculumItems[i]
		otherTeacher := "teacher-1"
		if item.Teacher == otherTeacher {
			otherTeacher = "teacher-2"
		}
		item.TeacherIDs = []string{item.Teacher, otherTeacher}
		if item.Kind == "lab" {
			item.TeacherMode = "reserved_all"
		} else {
			item.TeacherMode = "joint"
		}
	}

	got, err := portable.ToDataset()
	if err != nil {
		t.Fatalf("ToDataset() with synthetic teacher teams: %v", err)
	}
	for i, item := range got.Items {
		wantMode := "joint"
		if item.Kind == "lab" {
			wantMode = "reserved_all"
		}
		if item.TeacherMode != wantMode || len(item.TeacherIDs) != 2 {
			t.Fatalf("item %d teacher team has unexpected mode or size", i)
		}
		if item.Teacher != item.TeacherIDs[0] {
			t.Errorf("item %d legacy teacher is not the first team member", i)
		}
	}

	encoded := PortableFromDataset(got, "synthetic teacher teams round trip")
	for i, item := range encoded.CurriculumItems {
		if item.Teacher != item.TeacherIDs[0] || len(item.TeacherIDs) != 2 {
			t.Errorf("portable item %d did not preserve teacher order and legacy first teacher", i)
		}
	}
}

func TestPortableDatasetReadsLegacySingleTeacherPayload(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic legacy single teacher")
	for i := range portable.CurriculumItems {
		portable.CurriculumItems[i].TeacherIDs = nil
		portable.CurriculumItems[i].TeacherMode = ""
	}

	got, err := portable.ToDataset()
	if err != nil {
		t.Fatalf("ToDataset() with legacy teacher field: %v", err)
	}
	for i, item := range got.Items {
		if len(item.TeacherIDs) != 1 || item.TeacherIDs[0] != item.Teacher || item.TeacherMode != "single" {
			t.Errorf("legacy item %d did not normalize to its single teacher", i)
		}
	}
}

func TestPortableDatasetRejectsDuplicateTeacherIDs(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic duplicate teachers")
	item := &portable.CurriculumItems[0]
	item.TeacherIDs = []string{item.Teacher, item.Teacher}
	item.TeacherMode = "joint"
	if _, err := portable.ToDataset(); err == nil {
		t.Fatal("ToDataset() accepted duplicate teacher IDs")
	}
}

func TestPortableDatasetValidatesTeacherCompatibilityAndMode(t *testing.T) {
	t.Run("legacy teacher must match first ID", func(t *testing.T) {
		portable := PortableFromDataset(Build(), "synthetic mismatched primary teacher")
		item := &portable.CurriculumItems[0]
		otherTeacher := "teacher-1"
		if item.Teacher == otherTeacher {
			otherTeacher = "teacher-2"
		}
		item.TeacherIDs = []string{item.Teacher, otherTeacher}
		item.Teacher = "teacher-3"
		portable.CurriculumItems[0].TeacherMode = "joint"
		if _, err := portable.ToDataset(); err == nil {
			t.Fatal("ToDataset() accepted teacher different from first teacher_id")
		}
	})

	t.Run("mode must match item kind and team size", func(t *testing.T) {
		portable := PortableFromDataset(Build(), "synthetic mismatched mode")
		var item *PortableCurriculumItem
		for i := range portable.CurriculumItems {
			if portable.CurriculumItems[i].Kind != "lab" {
				item = &portable.CurriculumItems[i]
				break
			}
		}
		if item == nil {
			t.Fatal("synthetic fixture has no non-lab curriculum item")
		}
		otherTeacher := "teacher-1"
		if item.Teacher == otherTeacher {
			otherTeacher = "teacher-2"
		}
		item.TeacherIDs = []string{item.Teacher, otherTeacher}
		item.TeacherMode = "reserved_all"
		if _, err := portable.ToDataset(); err == nil {
			t.Fatal("ToDataset() accepted reserved_all for a non-lab teacher team")
		}
	})
}

func TestPortableEquipmentRoundTripNormalizesValues(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic equipment")
	portable.Rooms[0].Equipment = []string{" Projector ", "whiteboard", "", "PROJECTOR", "  HDMI "}
	portable.CurriculumItems[0].RequiredEquipment = []string{" Laptop ", "MIC", "laptop", " "}

	decoded, err := portable.ToDataset()
	if err != nil {
		t.Fatalf("ToDataset() with synthetic equipment: %v", err)
	}
	wantRoomEquipment := []string{"projector", "whiteboard", "hdmi"}
	wantRequired := []string{"laptop", "mic"}
	if !reflect.DeepEqual(decoded.Rooms[0].Equipment, wantRoomEquipment) {
		t.Errorf("room equipment = %v, want normalized unique values", decoded.Rooms[0].Equipment)
	}
	if !reflect.DeepEqual(decoded.Items[0].RequiredEquipment, wantRequired) {
		t.Errorf("required equipment = %v, want normalized unique values", decoded.Items[0].RequiredEquipment)
	}

	encoded := PortableFromDataset(decoded, "synthetic equipment round trip")
	if !reflect.DeepEqual(encoded.Rooms[0].Equipment, wantRoomEquipment) {
		t.Errorf("portable room equipment = %v, want normalized unique values", encoded.Rooms[0].Equipment)
	}
	if !reflect.DeepEqual(encoded.CurriculumItems[0].RequiredEquipment, wantRequired) {
		t.Errorf("portable required equipment = %v, want normalized unique values", encoded.CurriculumItems[0].RequiredEquipment)
	}
}

func TestPortableNonPhysicalLocationsDoNotRequireRoomsOrRoomTypes(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic nonphysical locations")
	portable.RoomTypes = nil
	portable.Buildings = nil
	portable.Rooms = nil
	portable.RoomAvail = nil
	locationKinds := []string{"shared_facility", "online", "external"}
	for i := range portable.CurriculumItems {
		portable.CurriculumItems[i].LocationKind = locationKinds[i%len(locationKinds)]
		portable.CurriculumItems[i].RoomType = ""
	}

	got, err := portable.ToDataset()
	if err != nil {
		t.Fatalf("ToDataset() without rooms for online lessons: %v", err)
	}
	if len(got.RoomTypes) != 0 || len(got.Buildings) != 0 || len(got.Rooms) != 0 {
		t.Errorf("nonphysical dataset unexpectedly retained room resources")
	}
	for i, item := range got.Items {
		if item.LocationKind != locationKinds[i%len(locationKinds)] || item.RoomType != "" {
			t.Errorf("nonphysical item %d did not preserve its location kind and empty room type", i)
		}
	}
	encoded := PortableFromDataset(got, "synthetic nonphysical round trip")
	if len(encoded.Rooms) != 0 || len(encoded.Buildings) != 0 || len(encoded.RoomTypes) != 0 {
		t.Errorf("nonphysical round trip unexpectedly exported room resources")
	}
	for i, item := range encoded.CurriculumItems {
		if item.LocationKind != locationKinds[i%len(locationKinds)] || item.RoomType != "" {
			t.Errorf("portable nonphysical item %d did not round-trip without a room type", i)
		}
	}
}

func TestPortableLocationKindDefaultsAndValidates(t *testing.T) {
	t.Run("empty kind defaults to physical room", func(t *testing.T) {
		portable := PortableFromDataset(Build(), "synthetic default location")
		portable.CurriculumItems[0].LocationKind = ""
		got, err := portable.ToDataset()
		if err != nil {
			t.Fatalf("ToDataset() with legacy empty location kind: %v", err)
		}
		if got.Items[0].LocationKind != "physical_room" {
			t.Errorf("empty location kind normalized to %q, want physical_room", got.Items[0].LocationKind)
		}
	})

	t.Run("physical room requires room type", func(t *testing.T) {
		portable := PortableFromDataset(Build(), "synthetic missing room type")
		portable.CurriculumItems[0].LocationKind = "physical_room"
		portable.CurriculumItems[0].RoomType = ""
		if _, err := portable.ToDataset(); err == nil {
			t.Fatal("ToDataset() accepted a physical-room item without room_type")
		}
	})

	t.Run("invalid kind rejected", func(t *testing.T) {
		portable := PortableFromDataset(Build(), "synthetic invalid location kind")
		portable.CurriculumItems[0].LocationKind = "somewhere"
		if _, err := portable.ToDataset(); err == nil {
			t.Fatal("ToDataset() accepted an invalid location kind")
		}
	})
}

func TestPortableDatasetRejectsUnknownReferences(t *testing.T) {
	portable := PortableFromDataset(Build(), "demo")
	portable.CurriculumItems[0].Teacher = "missing-teacher"
	if _, err := portable.ToDataset(); err == nil {
		t.Fatal("ToDataset() accepted an unknown teacher")
	}
}

func TestPortableDatasetRejectsUnsupportedVersion(t *testing.T) {
	portable := PortableFromDataset(Build(), "demo")
	portable.Version = 1
	if _, err := portable.ToDataset(); err == nil {
		t.Fatal("ToDataset() accepted an unsupported version")
	}
}

func TestProjectSemesterHours(t *testing.T) {
	tests := []struct {
		hours, weeks, weekly, biweekly int
	}{
		{36, 18, 1, 0},
		{18, 18, 0, 1},
		{54, 18, 1, 1},
		{72, 18, 2, 0},
		{36, 16, 1, 0},
		{40, 1, 20, 0},
		{2080, 52, 20, 0},
	}
	for _, tt := range tests {
		weekly, biweekly, err := ProjectSemesterHours(tt.hours, tt.weeks)
		if err != nil {
			t.Fatalf("ProjectSemesterHours(%d, %d): %v", tt.hours, tt.weeks, err)
		}
		if weekly != tt.weekly || biweekly != tt.biweekly {
			t.Errorf("ProjectSemesterHours(%d, %d) = (%d, %d), want (%d, %d)",
				tt.hours, tt.weeks, weekly, biweekly, tt.weekly, tt.biweekly)
		}
	}
}

func TestProjectSemesterHoursRejectsUnsupportedLoad(t *testing.T) {
	if _, _, err := ProjectSemesterHours(41, 1); err == nil {
		t.Fatal("ProjectSemesterHours() accepted more than 40 hours per week")
	}
	if _, _, err := ProjectSemesterHours(2081, 52); err == nil {
		t.Fatal("ProjectSemesterHours() accepted more than 2080 semester hours")
	}
}

func TestPortableExternalTeacherBlocksRoundTrip(t *testing.T) {
	original := Build()
	original.ExternalTeacherBlocks = []ExternalTeacherBlock{{Teacher: 0, Day: 2, Period: 1}}
	portable := PortableFromDataset(original, "synthetic windows")
	decoded, err := portable.ToDataset()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.ExternalTeacherBlocks, original.ExternalTeacherBlocks) || !reflect.DeepEqual(decoded.TeacherAvail, original.TeacherAvail) {
		t.Fatal("external and manual blocks did not round-trip independently")
	}
	portable.ExternalTeacherBlocks[0].Teacher = "unknown"
	if _, err := portable.ToDataset(); err == nil {
		t.Fatal("unknown external teacher accepted")
	}
}

func TestPortableTeacherMissingShortNameUsesSourceName(t *testing.T) {
	portable := PortableFromDataset(Build(), "synthetic teacher display")
	portable.Teachers[0].FullName = "Example Teacher"
	portable.Teachers[0].ShortName = ""
	decoded, err := portable.ToDataset()
	if err != nil {
		t.Fatal(err)
	}
	if got := decoded.Teachers[0].ShortName; got != "Example Teacher" {
		t.Fatalf("teacher short name = %q", got)
	}
}
