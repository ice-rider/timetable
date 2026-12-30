package seed

import (
	"fmt"
	"slices"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// PortableFormat is the format name used by dataset dump files.
const PortableFormat = "timetable-dataset"

// PortableVersion is the current supported dump schema version.
const PortableVersion = 2

// DefaultSemesterWeeks is the default number of teaching weeks in a semester.
const DefaultSemesterWeeks = 18

// PortableDataset is the editable JSON exchange format for a timetable planning dataset.
type PortableDataset struct {
	Format                string                         `json:"format"`
	Version               int                            `json:"version"`
	Name                  string                         `json:"name,omitempty"`
	SourceNotes           []string                       `json:"source_notes,omitempty"`
	ExactWeeks            bool                           `json:"exact_weeks,omitempty"`
	SemesterWeeks         int                            `json:"semester_weeks"`
	TimeGrid              PortableTimeGrid               `json:"time_grid"`
	Periods               []PortablePeriod               `json:"periods"`
	RoomTypes             []PortableRoomType             `json:"room_types"`
	Buildings             []PortableBuilding             `json:"buildings"`
	Rooms                 []PortableRoom                 `json:"rooms"`
	Groups                []PortableGroup                `json:"groups"`
	Subgroups             []PortableSubgroup             `json:"subgroups"`
	Teachers              []PortableTeacher              `json:"teachers"`
	Disciplines           []PortableDiscipline           `json:"disciplines"`
	TeacherAvail          []PortableTeacherAvailability  `json:"teacher_availability,omitempty"`
	ExternalPE            []PortableExternalPE           `json:"external_pe,omitempty"`
	ExternalTeacherBlocks []PortableExternalTeacherBlock `json:"external_teacher_blocks,omitempty"`
	RoomAvail             []PortableRoomAvailability     `json:"room_availability,omitempty"`
	CurriculumItems       []PortableCurriculumItem       `json:"curriculum_items"`
}

// PortableTimeGrid describes the weekly timetable grid.
type PortableTimeGrid struct {
	Days          int `json:"days"`
	PeriodsPerDay int `json:"periods_per_day"`
}

// PortablePeriod describes a period in the bell schedule.
type PortablePeriod struct {
	Number int    `json:"number"`
	Start  string `json:"start"`
	End    string `json:"end"`
}

// PortableRoomType describes a schedulable room category.
type PortableRoomType struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// PortableBuilding describes a campus building with a stable import key.
type PortableBuilding struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// PortableRoom describes a room and references its building and type by key.
type PortableRoom struct {
	SourceDepartment string   `json:"source_department,omitempty"`
	SourceFloor      string   `json:"source_floor,omitempty"`
	SourceStatus     string   `json:"source_status,omitempty"`
	Key              string   `json:"key"`
	Building         string   `json:"building"`
	Name             string   `json:"name"`
	Type             string   `json:"type"`
	Capacity         int      `json:"capacity"`
	Equipment        []string `json:"equipment,omitempty"`
}

// PortableGroup describes a student group.
type PortableGroup struct {
	Key            string `json:"key"`
	Course         int    `json:"course"`
	Size           int    `json:"size"`
	StudyForm      string `json:"study_form,omitempty"`
	EducationLevel string `json:"education_level,omitempty"`
	Program        string `json:"program,omitempty"`
	Faculty        string `json:"faculty,omitempty"`
	DepartmentKey  string `json:"department_key,omitempty"`
	CalendarKey    string `json:"calendar_key,omitempty"`
	VUCDay         string `json:"vuc_day,omitempty"`
	VUCDayNote     string `json:"vuc_day_note,omitempty"`
}

// PortableSubgroup describes a division and part of a group.
type PortableSubgroup struct {
	Group    string `json:"group"`
	Division string `json:"division"`
	Part     int    `json:"part"`
	Size     int    `json:"size"`
}

// PortableTeacher describes a teacher with a stable import key.
type PortableTeacher struct {
	Key       string `json:"key"`
	FullName  string `json:"full_name"`
	ShortName string `json:"short_name,omitempty"`
}

// PortableDiscipline describes a subject with a stable import key.
type PortableDiscipline struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// PortableTeacherAvailability stores one availability exception.
type PortableTeacherAvailability struct {
	Teacher string          `json:"teacher"`
	Day     int             `json:"day"`
	Period  int             `json:"period"`
	Parity  db.Parity       `json:"parity"`
	Status  db.Availability `json:"status"`
}

// PortableExternalTeacherBlock stores a confirmed restriction separately from manual availability.
type PortableExternalTeacherBlock struct {
	Teacher string `json:"teacher"`
	Day     int    `json:"day"`
	Period  int    `json:"period"`
}

// PortableRoomAvailability stores one room availability exception.
type PortableRoomAvailability struct {
	Room   string          `json:"room"`
	Day    int             `json:"day"`
	Period int             `json:"period"`
	Parity db.Parity       `json:"parity"`
	Status db.Availability `json:"status"`
}

// PortableAudience points a curriculum item at a group or subgroup.
type PortableAudience struct {
	Group    string `json:"group"`
	Division string `json:"division,omitempty"`
	Part     int    `json:"part,omitempty"`
}

// PreferredSlot identifies a preferred weekday and period in the portable dataset.
type PreferredSlot = domain.PreferredSlot

// PortableCurriculumItem describes a subject's academic-hour load for one semester.
type PortableCurriculumItem struct {
	PreferredSlots          []PreferredSlot    `json:"preferred_slots,omitempty"`
	DisplayRoom             string             `json:"display_room,omitempty"`
	DepartmentKey           string             `json:"department_key,omitempty"`
	Discipline              string             `json:"discipline"`
	Kind                    db.LessonKind      `json:"kind"`
	Teacher                 string             `json:"teacher"`
	TeacherIDs              []string           `json:"teacher_ids,omitempty"`
	TeacherMode             string             `json:"teacher_mode,omitempty"`
	RequiredEquipment       []string           `json:"required_equipment,omitempty"`
	LocationKind            string             `json:"location_kind,omitempty"`
	RoomType                string             `json:"room_type,omitempty"`
	SemesterHours           int                `json:"semester_hours"`
	DraftReserveOccurrences int                `json:"draft_reserve_occurrences,omitempty"`
	Audience                []PortableAudience `json:"audience"`
}

// ToDataset validates references and converts the portable names/keys into the indexed
// representation used by the transactional seed loader.
func (p PortableDataset) ToDataset() (*Dataset, error) {
	if p.Format != PortableFormat || p.Version != PortableVersion {
		return nil, fmt.Errorf("unsupported dataset format/version: %q/%d", p.Format, p.Version)
	}
	if p.TimeGrid.Days < 1 || p.TimeGrid.Days > 7 || p.TimeGrid.PeriodsPerDay < 1 || p.TimeGrid.PeriodsPerDay > 16 {
		return nil, fmt.Errorf("time_grid days and periods_per_day must be between 1..7 and 1..16")
	}
	if p.SemesterWeeks < 1 || p.SemesterWeeks > 52 {
		return nil, fmt.Errorf("semester_weeks must be between 1 and 52")
	}
	d := &Dataset{Days: p.TimeGrid.Days, PeriodsPerDay: p.TimeGrid.PeriodsPerDay, ExactWeeks: p.ExactWeeks, SemesterWeeks: p.SemesterWeeks}
	for _, v := range p.Periods {
		if v.Number != len(d.Periods)+1 {
			return nil, fmt.Errorf("period numbers must be sequential starting at 1")
		}
		start, err := clockMinutes(v.Start)
		if err != nil {
			return nil, fmt.Errorf("period %d start: %w", v.Number, err)
		}
		end, err := clockMinutes(v.End)
		if err != nil || end <= start {
			return nil, fmt.Errorf("period %d end must be a valid time after start", v.Number)
		}
		d.Periods = append(d.Periods, Period{Number: v.Number, Start: start, End: end})
	}
	if len(d.Periods) != d.PeriodsPerDay {
		return nil, fmt.Errorf("periods must contain exactly %d entries", d.PeriodsPerDay)
	}

	roomTypeIndex := map[string]int{}
	for _, v := range p.RoomTypes {
		if strings.TrimSpace(v.Code) == "" || strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("room types require code and name")
		}
		if _, exists := roomTypeIndex[v.Code]; exists {
			return nil, fmt.Errorf("duplicate room type %q", v.Code)
		}
		roomTypeIndex[v.Code] = len(d.RoomTypes)
		d.RoomTypes = append(d.RoomTypes, RoomType(v))
	}

	buildingIndex := map[string]int{}
	for _, v := range p.Buildings {
		if err := addPortableKey(buildingIndex, v.Key, len(d.Buildings), "building"); err != nil {
			return nil, err
		}
		if strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("building %q name cannot be empty", v.Key)
		}
		d.Buildings = append(d.Buildings, Building{Name: v.Name, Address: v.Address})
	}
	roomIndex := map[string]int{}
	for _, v := range p.Rooms {
		if err := addPortableKey(roomIndex, v.Key, len(d.Rooms), "room"); err != nil {
			return nil, err
		}
		b, ok := buildingIndex[v.Building]
		if !ok {
			return nil, fmt.Errorf("room %q references unknown building %q", v.Key, v.Building)
		}
		if _, ok := roomTypeIndex[v.Type]; !ok {
			return nil, fmt.Errorf("room %q references unknown type %q", v.Key, v.Type)
		}
		if v.Capacity <= 0 {
			return nil, fmt.Errorf("room %q capacity must be positive", v.Key)
		}
		if strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("room %q name cannot be empty", v.Key)
		}
		d.Rooms = append(d.Rooms, Room{
			SourceDepartment: strings.TrimSpace(v.SourceDepartment),
			SourceFloor:      strings.TrimSpace(v.SourceFloor),
			SourceStatus:     strings.TrimSpace(v.SourceStatus),
			Building:         b, Name: v.Name, Type: v.Type, Capacity: v.Capacity,
			Equipment: domain.NormalizeEquipment(v.Equipment),
		})
	}
	groupIndex := map[string]int{}
	for _, v := range p.Groups {
		if err := addPortableKey(groupIndex, v.Key, len(d.Groups), "group"); err != nil {
			return nil, err
		}
		if strings.TrimSpace(v.Key) == "" || v.Course < 0 || v.Course > 6 || v.Size < 0 {
			return nil, fmt.Errorf("group %q requires a name, course between 0 and 6, and non-negative size", v.Key)
		}
		studyForm, err := domain.NormalizeStudyForm(v.StudyForm)
		if err != nil {
			return nil, fmt.Errorf("group %q study_form: %w", v.Key, err)
		}
		educationLevel, err := domain.NormalizeEducationLevel(v.EducationLevel)
		if err != nil {
			return nil, fmt.Errorf("group %q education_level: %w", v.Key, err)
		}
		if v.VUCDay != "" && !slices.Contains([]string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}, v.VUCDay) {
			return nil, fmt.Errorf("group %q has an invalid VUC day", v.Key)
		}
		if v.VUCDay == "" && strings.TrimSpace(v.VUCDayNote) != "" {
			return nil, fmt.Errorf("group %q has a VUC source note without a day", v.Key)
		}
		d.Groups = append(d.Groups, Group{
			Name: strings.TrimSpace(v.Key), Course: v.Course, Size: v.Size,
			StudyForm: studyForm, EducationLevel: educationLevel,
			Program: strings.TrimSpace(v.Program), Faculty: strings.TrimSpace(v.Faculty),
			DepartmentKey: strings.TrimSpace(v.DepartmentKey), CalendarKey: strings.TrimSpace(v.CalendarKey),
			VUCDay: strings.TrimSpace(v.VUCDay), VUCDayNote: strings.TrimSpace(v.VUCDayNote),
		})
	}
	subgroupIndex := map[string]bool{}
	for _, v := range p.Subgroups {
		g, ok := groupIndex[v.Group]
		if !ok || v.Division == "" || v.Part < 1 || v.Size < 0 {
			return nil, fmt.Errorf("invalid subgroup %q/%s/%d", v.Group, v.Division, v.Part)
		}
		key := fmt.Sprintf("%d/%s/%d", g, v.Division, v.Part)
		if subgroupIndex[key] {
			return nil, fmt.Errorf("duplicate subgroup %q/%s/%d", v.Group, v.Division, v.Part)
		}
		subgroupIndex[key] = true
		d.Subgroups = append(d.Subgroups, Subgroup{Group: g, Division: v.Division, Part: v.Part, Size: v.Size})
	}
	teacherIndex := map[string]int{}
	for _, v := range p.Teachers {
		if err := addPortableKey(teacherIndex, v.Key, len(d.Teachers), "teacher"); err != nil {
			return nil, err
		}
		if strings.TrimSpace(v.FullName) == "" {
			return nil, fmt.Errorf("teacher %q full_name cannot be empty", v.Key)
		}
		shortName := strings.TrimSpace(v.ShortName)
		if shortName == "" {
			shortName = strings.TrimSpace(v.FullName)
		}
		d.Teachers = append(d.Teachers, Teacher{FullName: v.FullName, ShortName: shortName})
	}
	disciplineIndex := map[string]int{}
	for _, v := range p.Disciplines {
		if err := addPortableKey(disciplineIndex, v.Key, len(d.Disciplines), "discipline"); err != nil {
			return nil, err
		}
		if strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("discipline %q name cannot be empty", v.Key)
		}
		d.Disciplines = append(d.Disciplines, v.Name)
	}
	for _, v := range p.TeacherAvail {
		t, ok := teacherIndex[v.Teacher]
		if !ok {
			return nil, fmt.Errorf("teacher availability references unknown teacher %q", v.Teacher)
		}
		if err := validatePortableAvailability(v.Day, v.Period, v.Parity, v.Status, d); err != nil {
			return nil, err
		}
		d.TeacherAvail = append(d.TeacherAvail, TeacherAvailability{Teacher: t, Day: v.Day, Period: v.Period, Parity: v.Parity, Status: v.Status})
	}
	if err := p.decodeExternalPE(d, groupIndex, subgroupIndex, teacherIndex); err != nil {
		return nil, err
	}
	for _, v := range p.ExternalTeacherBlocks {
		teacher, ok := teacherIndex[v.Teacher]
		if !ok {
			return nil, fmt.Errorf("external block references unknown teacher %q", v.Teacher)
		}
		if err := validatePortableAvailability(v.Day, v.Period, db.ParityEvery, db.AvailabilityUnavailable, d); err != nil {
			return nil, err
		}
		d.ExternalTeacherBlocks = append(d.ExternalTeacherBlocks, ExternalTeacherBlock{Teacher: teacher, Day: v.Day, Period: v.Period})
	}
	for _, v := range p.RoomAvail {
		r, ok := roomIndex[v.Room]
		if !ok {
			return nil, fmt.Errorf("room availability references unknown room %q", v.Room)
		}
		if err := validatePortableAvailability(v.Day, v.Period, v.Parity, v.Status, d); err != nil {
			return nil, err
		}
		d.RoomAvail = append(d.RoomAvail, RoomAvailability{Room: r, Day: v.Day, Period: v.Period, Parity: v.Parity, Status: v.Status})
	}
	for i, v := range p.CurriculumItems {
		disc, hasDisc := disciplineIndex[v.Discipline]
		if !hasDisc {
			return nil, fmt.Errorf("curriculum_items[%d] references unknown discipline", i)
		}
		if !v.Kind.Valid() {
			return nil, fmt.Errorf("curriculum_items[%d] kind must be lecture, seminar, or lab", i)
		}
		locationKind := domain.LocationKind(v.LocationKind).Effective()
		if !locationKind.Valid() {
			return nil, fmt.Errorf("curriculum_items[%d] has invalid location_kind %q", i, v.LocationKind)
		}
		teacherKeys := append([]string(nil), v.TeacherIDs...)
		if len(teacherKeys) == 0 {
			if strings.TrimSpace(v.Teacher) == "" {
				return nil, fmt.Errorf("curriculum_items[%d] requires teacher or teacher_ids", i)
			}
			teacherKeys = []string{v.Teacher}
		} else if v.Teacher != "" && v.Teacher != teacherKeys[0] {
			return nil, fmt.Errorf("curriculum_items[%d] teacher must match the first teacher_id", i)
		}
		teacherIDs := make([]int, 0, len(teacherKeys))
		seenTeachers := make(map[string]struct{}, len(teacherKeys))
		for _, key := range teacherKeys {
			if _, duplicate := seenTeachers[key]; duplicate {
				return nil, fmt.Errorf("curriculum_items[%d] contains duplicate teacher_id %q", i, key)
			}
			seenTeachers[key] = struct{}{}
			teacherID, ok := teacherIndex[key]
			if !ok {
				return nil, fmt.Errorf("curriculum_items[%d] references unknown teacher %q", i, key)
			}
			teacherIDs = append(teacherIDs, teacherID)
		}
		teacherMode := teacherModeFor(v.Kind, len(teacherIDs))
		if v.TeacherMode != "" && v.TeacherMode != teacherMode {
			return nil, fmt.Errorf("curriculum_items[%d] teacher_mode %q does not match %q", i, v.TeacherMode, teacherMode)
		}
		teacher := teacherIDs[0]
		if v.RoomType == "" && locationKind == domain.PhysicalRoom {
			return nil, fmt.Errorf("curriculum_items[%d] requires room_type for physical_room location", i)
		}
		if v.RoomType != "" {
			if _, ok := roomTypeIndex[v.RoomType]; !ok {
				return nil, fmt.Errorf("curriculum_items[%d] references unknown room_type %q", i, v.RoomType)
			}
		}
		if v.DraftReserveOccurrences < 0 || v.DraftReserveOccurrences > 16 {
			return nil, fmt.Errorf("curriculum_items[%d] draft_reserve_occurrences must be 0..16", i)
		}
		if v.DraftReserveOccurrences > 0 && (!p.ExactWeeks || v.Kind == db.LessonKindLab ||
			!engine.CourseTermEditable(string(v.Kind), d.Disciplines[disc], v.SemesterHours)) {
			return nil, fmt.Errorf("curriculum_items[%d] draft reserve requires an ordinary exact-week course", i)
		}
		weekly, biweekly, err := ProjectSemesterHours(v.SemesterHours, p.SemesterWeeks)
		if err != nil {
			return nil, fmt.Errorf("curriculum_items[%d]: %w", i, err)
		}
		if p.ExactWeeks {
			blockHours := 2
			if v.Kind == db.LessonKindLab && v.SemesterHours%4 == 0 {
				blockHours = 4
			}
			needed := (v.SemesterHours + blockHours*p.SemesterWeeks - 1) / (blockHours * p.SemesterWeeks)
			if weekly+biweekly < needed {
				weekly, biweekly = needed, 0
			}
			if weekly+biweekly == 0 {
				weekly = 1
			}
		}
		for _, slot := range v.PreferredSlots {
			day, err := domain.ParseDay(slot.Day)
			if err != nil || int(day) >= d.Days || slot.Period == 0 || int(slot.Period) > d.PeriodsPerDay {
				return nil, fmt.Errorf("curriculum_items[%d] has a preference outside the time grid", i)
			}
		}
		if v.DisplayRoom != "" && locationKind != domain.SharedFacility {
			return nil, fmt.Errorf("curriculum_items[%d] display room is only valid for shared facilities", i)
		}
		it := Item{
			PreferredSlots: v.PreferredSlots, DisplayRoom: v.DisplayRoom,
			DepartmentKey: strings.TrimSpace(v.DepartmentKey),
			Discipline:    disc, Kind: v.Kind, Teacher: teacher, TeacherIDs: teacherIDs, TeacherMode: teacherMode,
			RequiredEquipment: domain.NormalizeEquipment(v.RequiredEquipment),
			LocationKind:      string(locationKind),
			RoomType:          v.RoomType, SemesterHours: v.SemesterHours, Weekly: weekly, Biweekly: biweekly,
			DraftReserveOccurrences: v.DraftReserveOccurrences,
		}
		seenAudience := map[string]bool{}
		for _, member := range v.Audience {
			g, ok := groupIndex[member.Group]
			if !ok {
				return nil, fmt.Errorf("curriculum_items[%d] references unknown group %q", i, member.Group)
			}
			switch {
			case member.Division == "" && member.Part != 0:
				return nil, fmt.Errorf("curriculum_items[%d] whole-group audience part must be 0", i)
			case member.Division != "" && member.Part < 1:
				return nil, fmt.Errorf("curriculum_items[%d] subgroup audience requires part >= 1", i)
			case member.Division != "" && !subgroupIndex[fmt.Sprintf("%d/%s/%d", g, member.Division, member.Part)]:
				return nil, fmt.Errorf("curriculum_items[%d] references undefined subgroup %s/%s/%d", i, member.Group, member.Division, member.Part)
			}
			memberKey := fmt.Sprintf("%d/%s/%d", g, member.Division, member.Part)
			if seenAudience[memberKey] {
				return nil, fmt.Errorf("curriculum_items[%d] has duplicate audience members", i)
			}
			seenAudience[memberKey] = true
			it.Audience = append(it.Audience, Member{Group: g, Division: member.Division, Part: member.Part})
		}
		if len(it.Audience) == 0 {
			return nil, fmt.Errorf("curriculum_items[%d] audience cannot be empty", i)
		}
		d.Items = append(d.Items, it)
	}
	hasPhysicalRoomItem := false
	for _, item := range d.Items {
		if item.LocationKind == string(domain.PhysicalRoom) {
			hasPhysicalRoomItem = true
			break
		}
	}
	if len(d.Groups) == 0 || len(d.Teachers) == 0 || len(d.Disciplines) == 0 || len(d.Items) == 0 {
		return nil, fmt.Errorf("dataset must include groups, teachers, disciplines, and curriculum_items")
	}
	if hasPhysicalRoomItem && (len(d.RoomTypes) == 0 || len(d.Buildings) == 0 || len(d.Rooms) == 0) {
		return nil, fmt.Errorf("dataset with physical_room lessons must include room types, buildings, and rooms")
	}
	return d, nil
}

// PortableFromDataset creates a key-based JSON document from the demo dataset.
func PortableFromDataset(d *Dataset, name string) PortableDataset {
	weeks := d.SemesterWeeks
	if weeks == 0 {
		weeks = DefaultSemesterWeeks
	}
	p := PortableDataset{
		Format: PortableFormat, Version: PortableVersion, Name: name,
		ExactWeeks: d.ExactWeeks, SemesterWeeks: weeks,
		TimeGrid: PortableTimeGrid{Days: d.Days, PeriodsPerDay: d.PeriodsPerDay},
	}
	for _, v := range d.Periods {
		p.Periods = append(p.Periods, PortablePeriod{Number: v.Number, Start: clockString(v.Start), End: clockString(v.End)})
	}
	for _, v := range d.RoomTypes {
		p.RoomTypes = append(p.RoomTypes, PortableRoomType(v))
	}
	for i, v := range d.Buildings {
		p.Buildings = append(p.Buildings, PortableBuilding{Key: fmt.Sprintf("building-%d", i+1), Name: v.Name, Address: v.Address})
	}
	for i, v := range d.Rooms {
		p.Rooms = append(p.Rooms, PortableRoom{
			SourceDepartment: v.SourceDepartment, SourceFloor: v.SourceFloor, SourceStatus: v.SourceStatus,
			Key: fmt.Sprintf("room-%d", i+1), Building: fmt.Sprintf("building-%d", v.Building+1),
			Name: v.Name, Type: v.Type, Capacity: v.Capacity, Equipment: domain.NormalizeEquipment(v.Equipment),
		})
	}
	for _, v := range d.Groups {
		p.Groups = append(p.Groups, PortableGroup{
			Key: v.Name, Course: v.Course, Size: v.Size,
			StudyForm: v.StudyForm, EducationLevel: v.EducationLevel,
			Program: v.Program, Faculty: v.Faculty,
			DepartmentKey: v.DepartmentKey, CalendarKey: v.CalendarKey,
			VUCDay: v.VUCDay, VUCDayNote: v.VUCDayNote,
		})
	}
	for _, v := range d.Subgroups {
		p.Subgroups = append(p.Subgroups, PortableSubgroup{
			Group: d.Groups[v.Group].Name, Division: v.Division, Part: v.Part, Size: v.Size,
		})
	}
	for i, v := range d.Teachers {
		p.Teachers = append(p.Teachers, PortableTeacher{
			Key: fmt.Sprintf("teacher-%d", i+1), FullName: v.FullName, ShortName: v.ShortName,
		})
	}
	for i, v := range d.Disciplines {
		p.Disciplines = append(p.Disciplines, PortableDiscipline{Key: fmt.Sprintf("discipline-%d", i+1), Name: v})
	}
	for _, v := range d.TeacherAvail {
		p.TeacherAvail = append(p.TeacherAvail, PortableTeacherAvailability{
			Teacher: fmt.Sprintf("teacher-%d", v.Teacher+1), Day: v.Day, Period: v.Period,
			Parity: v.Parity, Status: v.Status,
		})
	}
	p.encodeExternalPE(d)
	for _, v := range d.ExternalTeacherBlocks {
		p.ExternalTeacherBlocks = append(p.ExternalTeacherBlocks, PortableExternalTeacherBlock{Teacher: fmt.Sprintf("teacher-%d", v.Teacher+1), Day: v.Day, Period: v.Period})
	}
	for _, v := range d.RoomAvail {
		p.RoomAvail = append(p.RoomAvail, PortableRoomAvailability{
			Room: fmt.Sprintf("room-%d", v.Room+1), Day: v.Day, Period: v.Period,
			Parity: v.Parity, Status: v.Status,
		})
	}
	for _, v := range d.Items {
		audience := make([]PortableAudience, 0, len(v.Audience))
		for _, m := range v.Audience {
			audience = append(audience, PortableAudience{
				Group: d.Groups[m.Group].Name, Division: m.Division, Part: m.Part,
			})
		}
		teacherIDs := v.TeacherIDs
		if len(teacherIDs) == 0 {
			teacherIDs = []int{v.Teacher}
		}
		portableTeachers := make([]string, 0, len(teacherIDs))
		for _, teacherID := range teacherIDs {
			portableTeachers = append(portableTeachers, fmt.Sprintf("teacher-%d", teacherID+1))
		}
		teacherMode := v.TeacherMode
		if teacherMode == "" {
			teacherMode = teacherModeFor(v.Kind, len(teacherIDs))
		}
		locationKind := domain.LocationKind(v.LocationKind).Effective()
		p.CurriculumItems = append(p.CurriculumItems, PortableCurriculumItem{
			PreferredSlots: v.PreferredSlots, DisplayRoom: v.DisplayRoom,
			DepartmentKey: v.DepartmentKey,
			Discipline:    fmt.Sprintf("discipline-%d", v.Discipline+1), Kind: v.Kind,
			Teacher: portableTeachers[0], TeacherIDs: portableTeachers, TeacherMode: teacherMode, RoomType: v.RoomType,
			RequiredEquipment: domain.NormalizeEquipment(v.RequiredEquipment),
			LocationKind:      string(locationKind),
			SemesterHours:     exactHours(v, p.SemesterWeeks), Audience: audience,
			DraftReserveOccurrences: v.DraftReserveOccurrences,
		})
	}
	return p
}

func teacherModeFor(kind db.LessonKind, teacherCount int) string {
	return domain.TeacherMode(string(kind), teacherCount)
}

// ProjectSemesterHours maps semester academic hours to supported weekly and alternating pairs.
// One weekly pair is two academic hours each teaching week; one alternating pair is one
// academic hour per teaching week on average. Non-exact totals are rounded to the nearest
// supported schedule frequency.
func ProjectSemesterHours(hours, semesterWeeks int) (weekly, biweekly int, err error) {
	if semesterWeeks < 1 || semesterWeeks > 52 {
		return 0, 0, fmt.Errorf("semester_weeks must be between 1 and 52")
	}
	if hours < 1 || hours > 40*semesterWeeks {
		return 0, 0, fmt.Errorf("semester_hours must be between 1 and %d", 40*semesterWeeks)
	}
	hourUnits := (hours + semesterWeeks/2) / semesterWeeks
	weekly, biweekly = hourUnits/2, hourUnits%2
	if weekly > 20 {
		return 0, 0, fmt.Errorf("semester_hours exceed the supported maximum schedule load")
	}
	return weekly, biweekly, nil
}

// ProjectedSemesterHours returns the semester hours represented by weekly/alternating pairs.
func ProjectedSemesterHours(weekly, biweekly, semesterWeeks int) int {
	return (2*weekly + biweekly) * semesterWeeks
}

func addPortableKey(index map[string]int, key string, value int, kind string) error {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return fmt.Errorf("%s key cannot be empty", kind)
	}
	if trimmed != key {
		return fmt.Errorf("%s key %q must not have surrounding whitespace", kind, key)
	}
	if _, exists := index[trimmed]; exists {
		return fmt.Errorf("duplicate %s key %q", kind, key)
	}
	index[trimmed] = value
	return nil
}

func validatePortableAvailability(day, period int, parity db.Parity, status db.Availability, d *Dataset) error {
	if day < 0 || day >= d.Days || period < 1 || period > d.PeriodsPerDay {
		return fmt.Errorf("availability day or period is outside the time grid")
	}
	if parity != db.ParityEvery && parity != db.ParityOdd && parity != db.ParityEven {
		return fmt.Errorf("availability parity must be every, odd, or even")
	}
	if !status.Valid() {
		return fmt.Errorf("availability status must be preferred, undesired, or unavailable")
	}
	return nil
}

func clockMinutes(s string) (int, error) {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 || len(s) != 5 {
		return 0, fmt.Errorf("must be HH:MM")
	}
	return h*60 + m, nil
}

func clockString(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func exactHours(item Item, weeks int) int {
	if item.SemesterHours > 0 {
		return item.SemesterHours
	}
	return ProjectedSemesterHours(item.Weekly, item.Biweekly, weeks)
}
