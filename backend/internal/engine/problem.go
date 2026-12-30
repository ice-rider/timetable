package engine

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
)

// Availability of a teacher or a room in one occupancy cell.
type Availability uint8

// Availability values. Available is the zero value: no restriction, no preference.
const (
	Available Availability = iota
	Preferred
	Undesired
	Unavailable
)

// None marks a missing index (e.g. a lesson without a room).
const None int32 = -1

// Problem is the immutable description of a timetabling instance: resources, lessons and
// their requirements. Entities are addressed by dense int32 indices; the *ID fields keep the
// database identifiers. A Problem is shared read-only by every Schedule and solver worker.
type Problem struct {
	ExternalPE        []ExternalPEInput
	PeriodTimes       []PeriodTime
	Grid              domain.Grid
	Faculties         []domain.Faculty
	Departments       []domain.Department
	DepartmentAliases []domain.DepartmentAlias
	Buildings         []Building
	Rooms             []Room
	Teachers          []Teacher
	Groups            []Group
	// Units are the audience atoms: every whole group and every subgroup that appears
	// anywhere in the curriculum.
	Units []Unit
	// Divisions counts distinct (group, division) pairs; Unit.Division indexes them.
	Divisions   int
	Disciplines []Discipline
	Lessons     []Lesson

	// MaxLessonsPerDay limits lessons per day for any group or teacher (H8); 0 = unlimited.
	MaxLessonsPerDay int

	// divisionGroup maps a division index to its group index.
	divisionGroup []int32
	divisionNames []string
	lessonIndex   map[domain.LessonID]int32
	roomIndex     map[domain.RoomID]int32
}

// LessonIndex returns the index of the lesson with the given database ID.
func (p *Problem) LessonIndex(id domain.LessonID) (int32, bool) {
	i, ok := p.lessonIndex[id]
	return i, ok
}

// DivisionName returns the source name of a subgroup division.
func (p *Problem) DivisionName(division int32) string {
	return p.divisionNames[division]
}

// RoomIndex returns the index of the room with the given database ID.
func (p *Problem) RoomIndex(id domain.RoomID) (int32, bool) {
	i, ok := p.roomIndex[id]
	return i, ok
}

// Building is a campus building (корпус).
type Building struct {
	ID   domain.BuildingID
	Name string
}

// Room is a teaching room.
type Room struct {
	DepartmentKeys []string
	Shared         bool
	ID             domain.RoomID
	Name           string
	Building       int32
	Type           string
	Capacity       int
	Equipment      []string
	// Avail has one entry per grid cell.
	Avail []Availability
}

// Teacher is a teacher with per-cell availability.
type Teacher struct {
	DatedBlocks    []DatedTeacherBlock
	ID             domain.TeacherID
	Name           string
	Avail          []Availability
	DepartmentKeys []string
}

// Group is a student group.
type Group struct {
	Course         int
	StudyForm      string
	EducationLevel string
	Program        string
	Faculty        string
	DepartmentKey  string
	CalendarKey    string
	VUCDay         string
	VUCDayNote     string

	ID   domain.GroupID
	Name string
	Size int
}

// Unit is a whole group (Division == None) or one subgroup of it.
type Unit struct {
	Group    int32
	Division int32
	Part     uint8
	Size     int
}

// Discipline is a subject.
type Discipline struct {
	ID   domain.DisciplineID
	Name string
}

// Lesson is one schedulable occurrence from the curriculum.
type Lesson struct {
	PreferredSlots    []domain.PreferredSlot
	DisplayRoom       string
	ID                domain.LessonID
	Item              int64 // curriculum item ID; lessons of one item are siblings
	DepartmentKey     string
	Discipline        int32
	Kind              string
	Teacher           int32 // First member for legacy consumers.
	Teachers          []int32
	TeacherMode       string
	Units             []int32
	SemesterHours     int
	Sequence          int
	Biweekly          bool
	DraftReserve      bool `json:"draft_reserve,omitempty"`
	RequiredEquipment []string
	LocationKind      domain.LocationKind
	RoomType          string
	// Size is the number of students attending.
	Size int
	// Rooms lists rooms of the required type, regardless of capacity.
	Rooms []int32
}

// DivisionGroup returns the group a division belongs to.
func (p *Problem) DivisionGroup(division int32) int32 {
	return p.divisionGroup[division]
}

// Input describes a problem in terms of database identifiers. NewProblem validates it and
// builds the indexed Problem.
type Input struct {
	ExternalPE        []ExternalPEInput
	PeriodTimes       []PeriodTime
	Grid              domain.Grid
	Faculties         []domain.Faculty
	Departments       []domain.Department
	DepartmentAliases []domain.DepartmentAlias
	MaxLessonsPerDay  int
	Buildings         []Building
	Rooms             []RoomInput
	Teachers          []TeacherInput
	Groups            []Group
	Subgroups         []SubgroupInput
	Disciplines       []Discipline
	Lessons           []LessonInput
}

// SlotAvailability is an availability exception for one slot.
type SlotAvailability struct {
	Slot   domain.Slot
	Status Availability
}

// RoomInput describes a room.
type RoomInput struct {
	DepartmentKeys []string
	Shared         bool
	ID             domain.RoomID
	Name           string
	Building       domain.BuildingID
	Type           string
	Capacity       int
	Equipment      []string
	Avail          []SlotAvailability
}

// DatedTeacherBlock excludes one period on a specific calendar date for a teacher.
type DatedTeacherBlock struct {
	Date   string `json:"date"`
	Period uint8  `json:"period"`
}

// TeacherInput supplies a teacher's identity, departments and recurring or date-specific availability.
type TeacherInput struct {
	DatedBlocks    []DatedTeacherBlock
	ID             domain.TeacherID
	Name           string
	Avail          []SlotAvailability
	DepartmentKeys []string
}

// SubgroupInput gives the size of a subgroup.
type SubgroupInput struct {
	Group    domain.GroupID
	Division string
	Part     uint8
	Size     int
}

// LessonInput describes a lesson.
type LessonInput struct {
	PreferredSlots    []domain.PreferredSlot
	DisplayRoom       string
	ID                domain.LessonID
	Item              int64
	DepartmentKey     string
	Discipline        domain.DisciplineID
	Kind              string
	Teacher           domain.TeacherID
	TeacherIDs        []domain.TeacherID
	TeacherMode       string
	Audience          domain.Audience
	SemesterHours     int
	Sequence          int
	Biweekly          bool
	DraftReserve      bool `json:"draft_reserve,omitempty"`
	RequiredEquipment []string
	LocationKind      domain.LocationKind
	RoomType          string
}

// ErrInvalidInput wraps every validation error returned by NewProblem.
var ErrInvalidInput = errors.New("invalid problem input")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidInput}, args...)...)
}

// NewProblem validates the input and builds an indexed Problem.
func NewProblem(in Input) (*Problem, error) {
	if err := in.Grid.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	b := &problemBuilder{
		p: &Problem{
			Grid: in.Grid, MaxLessonsPerDay: in.MaxLessonsPerDay,
			Faculties: slices.Clone(in.Faculties), Departments: slices.Clone(in.Departments), DepartmentAliases: slices.Clone(in.DepartmentAliases),
			lessonIndex: map[domain.LessonID]int32{}, roomIndex: map[domain.RoomID]int32{},
		},
		buildings: map[domain.BuildingID]int32{},
		teachers:  map[domain.TeacherID]int32{},
		groups:    map[domain.GroupID]int32{},
		discs:     map[domain.DisciplineID]int32{},
		units:     map[domain.Member]int32{},
		divisions: map[divisionKey]int32{},
		subSizes:  map[domain.Member]int{},
	}
	steps := []func(Input) error{
		b.addBuildings, b.addRooms, b.addTeachers, b.addGroups, b.addSubgroups, b.addDisciplines, b.addLessons, b.addExternalPE,
	}
	for _, step := range steps {
		if err := step(in); err != nil {
			return nil, err
		}
	}
	return b.p, nil
}

type divisionKey struct {
	group    int32
	division string
}

type problemBuilder struct {
	p         *Problem
	buildings map[domain.BuildingID]int32
	teachers  map[domain.TeacherID]int32
	groups    map[domain.GroupID]int32
	discs     map[domain.DisciplineID]int32
	units     map[domain.Member]int32
	divisions map[divisionKey]int32
	subSizes  map[domain.Member]int
}

func (b *problemBuilder) addBuildings(in Input) error {
	for _, x := range in.Buildings {
		if _, dup := b.buildings[x.ID]; dup {
			return invalid("duplicate building %d", x.ID)
		}
		b.buildings[x.ID] = int32(len(b.p.Buildings))
		b.p.Buildings = append(b.p.Buildings, x)
	}
	return nil
}

func (b *problemBuilder) addRooms(in Input) error {
	for _, x := range in.Rooms {
		if _, dup := b.p.roomIndex[x.ID]; dup {
			return invalid("duplicate room %d", x.ID)
		}
		bi, ok := b.buildings[x.Building]
		if !ok {
			return invalid("room %d: unknown building %d", x.ID, x.Building)
		}
		if x.Capacity <= 0 {
			return invalid("room %d: capacity must be positive", x.ID)
		}
		avail, err := b.cellAvailability(x.Avail)
		if err != nil {
			return invalid("room %d: %v", x.ID, err)
		}
		b.p.roomIndex[x.ID] = int32(len(b.p.Rooms))
		b.p.Rooms = append(b.p.Rooms, Room{
			DepartmentKeys: slices.Clone(x.DepartmentKeys), Shared: x.Shared,
			ID: x.ID, Name: x.Name, Building: bi, Type: x.Type, Capacity: x.Capacity, Equipment: domain.NormalizeEquipment(x.Equipment), Avail: avail,
		})
	}
	return nil
}

func (b *problemBuilder) addTeachers(in Input) error {
	for _, x := range in.Teachers {
		if _, dup := b.teachers[x.ID]; dup {
			return invalid("duplicate teacher %d", x.ID)
		}
		avail, err := b.cellAvailability(x.Avail)
		if err != nil {
			return invalid("teacher %d: %v", x.ID, err)
		}
		b.teachers[x.ID] = int32(len(b.p.Teachers))
		b.p.Teachers = append(b.p.Teachers, Teacher{ID: x.ID, Name: x.Name, Avail: avail, DatedBlocks: slices.Clone(x.DatedBlocks), DepartmentKeys: slices.Clone(x.DepartmentKeys)})
	}
	return nil
}

func (b *problemBuilder) addGroups(in Input) error {
	for _, x := range in.Groups {
		if _, dup := b.groups[x.ID]; dup {
			return invalid("duplicate group %d", x.ID)
		}
		if x.Size < 0 {
			return invalid("group %d: negative size", x.ID)
		}
		b.groups[x.ID] = int32(len(b.p.Groups))
		b.p.Groups = append(b.p.Groups, x)
	}
	return nil
}

func (b *problemBuilder) addSubgroups(in Input) error {
	for _, x := range in.Subgroups {
		if _, ok := b.groups[x.Group]; !ok {
			return invalid("subgroup of unknown group %d", x.Group)
		}
		if x.Division == "" || x.Part == 0 || x.Size < 0 {
			return invalid("subgroup %d/%s/%d: invalid", x.Group, x.Division, x.Part)
		}
		b.subSizes[domain.Subgroup(x.Group, x.Division, x.Part)] = x.Size
	}
	return nil
}

func (b *problemBuilder) addDisciplines(in Input) error {
	for _, x := range in.Disciplines {
		if _, dup := b.discs[x.ID]; dup {
			return invalid("duplicate discipline %d", x.ID)
		}
		b.discs[x.ID] = int32(len(b.p.Disciplines))
		b.p.Disciplines = append(b.p.Disciplines, x)
	}
	return nil
}

func (b *problemBuilder) addLessons(in Input) error {
	roomsByType := map[string][]int32{}
	for i, r := range b.p.Rooms {
		roomsByType[r.Type] = append(roomsByType[r.Type], int32(i))
	}
	for _, x := range in.Lessons {
		if _, dup := b.p.lessonIndex[x.ID]; dup {
			return invalid("duplicate lesson %d", x.ID)
		}
		ids := x.TeacherIDs
		if len(ids) == 0 && (x.Kind != "curator" || x.Teacher != 0) {
			ids = []domain.TeacherID{x.Teacher}
		} else if x.Teacher != 0 && x.Teacher != ids[0] {
			return invalid("lesson %d: inconsistent first teacher", x.ID)
		}
		team := make([]int32, 0, len(ids))
		for _, id := range ids {
			t, ok := b.teachers[id]
			if !ok || slices.Contains(team, t) {
				return invalid("lesson %d: unknown or repeated teacher %d", x.ID, id)
			}
			team = append(team, t)
		}
		mode := domain.TeacherMode(x.Kind, len(team))
		if x.TeacherMode != "" && x.TeacherMode != mode {
			return invalid("lesson %d: invalid teacher mode", x.ID)
		}
		di, ok := b.discs[x.Discipline]
		if !ok {
			return invalid("lesson %d: unknown discipline %d", x.ID, x.Discipline)
		}
		if len(x.Audience) == 0 {
			return invalid("lesson %d: empty audience", x.ID)
		}
		if !x.LocationKind.Valid() {
			return invalid("lesson %d: invalid location kind", x.ID)
		}
		firstTeacher := None
		if len(team) > 0 {
			firstTeacher = team[0]
		}
		l := Lesson{PreferredSlots: slices.Clone(x.PreferredSlots), DisplayRoom: x.DisplayRoom, LocationKind: x.LocationKind.Effective(), DepartmentKey: x.DepartmentKey,
			ID: x.ID, Item: x.Item, Discipline: di, Kind: x.Kind, Teacher: firstTeacher, Teachers: team, TeacherMode: mode,
			SemesterHours: x.SemesterHours, Sequence: x.Sequence, Biweekly: x.Biweekly, DraftReserve: x.DraftReserve, RoomType: x.RoomType, RequiredEquipment: domain.NormalizeEquipment(x.RequiredEquipment),
		}
		l.Rooms = roomsByType[x.RoomType]
		if len(l.RequiredEquipment) > 0 {
			l.Rooms = nil
			for _, idx := range roomsByType[x.RoomType] {
				if b.p.Rooms[idx].HasEquipment(l.RequiredEquipment) {
					l.Rooms = append(l.Rooms, idx)
				}
			}
		}
		if !l.RequiresRoom() {
			l.Rooms = nil
		}
		for _, m := range x.Audience {
			u, err := b.unit(m)
			if err != nil {
				return invalid("lesson %d: %v", x.ID, err)
			}
			l.Units = append(l.Units, u)
			l.Size += b.p.Units[u].Size
		}
		b.p.lessonIndex[x.ID] = int32(len(b.p.Lessons))
		b.p.Lessons = append(b.p.Lessons, l)
	}
	return nil
}

// unit returns the index of the audience unit for m, creating it on first use.
func (b *problemBuilder) unit(m domain.Member) (int32, error) {
	if u, ok := b.units[m]; ok {
		return u, nil
	}
	gi, ok := b.groups[m.Group]
	if !ok {
		return 0, fmt.Errorf("unknown group %d", m.Group)
	}
	u := Unit{Group: gi, Division: None, Size: b.p.Groups[gi].Size}
	if !m.IsWhole() {
		if m.Part == 0 {
			return 0, fmt.Errorf("group %d division %q: part must be positive", m.Group, m.Division)
		}
		key := divisionKey{gi, m.Division}
		d, ok := b.divisions[key]
		if !ok {
			d = int32(b.p.Divisions)
			b.divisions[key] = d
			b.p.Divisions++
			b.p.divisionGroup = append(b.p.divisionGroup, gi)
			b.p.divisionNames = append(b.p.divisionNames, m.Division)
		}
		u.Division = d
		u.Part = m.Part
		if size, ok := b.subSizes[m]; ok {
			u.Size = size
		}
	}
	idx := int32(len(b.p.Units))
	b.units[m] = idx
	b.p.Units = append(b.p.Units, u)
	return idx, nil
}

// cellAvailability expands slot exceptions into a per-cell array. When several entries cover
// one cell, the most restrictive wins.
func (b *problemBuilder) cellAvailability(list []SlotAvailability) ([]Availability, error) {
	if len(list) == 0 {
		return nil, nil
	}
	g := b.p.Grid
	out := make([]Availability, g.CellCount())
	sorted := append([]SlotAvailability(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Status < sorted[j].Status })
	for _, a := range sorted {
		if !g.Contains(a.Slot) {
			return nil, fmt.Errorf("availability slot %v outside grid", a.Slot)
		}
		for _, c := range g.Cells(a.Slot) {
			out[c] = max(out[c], a.Status)
		}
	}
	return out, nil
}

// TeacherAvail returns the teacher's availability in a cell.
func (p *Problem) TeacherAvail(t int32, cell int) Availability {
	if a := p.Teachers[t].Avail; a != nil {
		return a[cell]
	}
	return Available
}

// RoomAvail returns the room's availability in a cell.
func (p *Problem) RoomAvail(r int32, cell int) Availability {
	if a := p.Rooms[r].Avail; a != nil {
		return a[cell]
	}
	return Available
}

// HasTeacher checks membership by persistent ID.
func (p *Problem) HasTeacher(l *Lesson, id domain.TeacherID) bool {
	for _, t := range l.Teachers {
		if p.Teachers[t].ID == id {
			return true
		}
	}
	return false
}

// TeamUnavailable reports whether any reserved teacher is unavailable.
func (p *Problem) TeamUnavailable(l *Lesson, cell int) bool {
	for _, t := range l.Teachers {
		if p.TeacherAvail(t, cell) == Unavailable {
			return true
		}
	}
	return false
}

// TeacherNames returns the full ordered roster for display.
func (p *Problem) TeacherNames(l *Lesson) string {
	names := make([]string, len(l.Teachers))
	for i, t := range l.Teachers {
		names[i] = p.Teachers[t].Name
	}
	return strings.Join(names, ", ")
}

// HasEquipment checks every mandatory item against the room inventory.
func (r *Room) HasEquipment(required []string) bool {
	for _, item := range required {
		if !slices.Contains(r.Equipment, item) {
			return false
		}
	}
	return true
}

// RequiresRoom is true for exclusive physical classrooms, including legacy lessons.
func (l Lesson) RequiresRoom() bool { return l.LocationKind.Effective() == domain.PhysicalRoom }
