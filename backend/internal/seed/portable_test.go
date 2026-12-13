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
