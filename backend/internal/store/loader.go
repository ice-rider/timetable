package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	roomingest "github.com/istu-pro-dev/timetable/backend/internal/ingest/rooms"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// ErrNoTimeGrid is returned when the time grid has not been configured yet.
var ErrNoTimeGrid = errors.New("time grid is not configured")

var errAssignmentRoomNotInInput = errors.New("assignment room is not in timetable input")

// LoadProblem reads reference data and lessons and builds the engine problem.
func (s *Store) LoadProblem(ctx context.Context) (*engine.Problem, error) {
	p, _, err := s.LoadActiveProblem(ctx)
	return p, err
}

func (s *Store) loadInput(ctx context.Context) (engine.Input, error) {
	return s.loadInputWithHistoricalRooms(ctx, false)
}

func (s *Store) loadInputWithHistoricalRooms(ctx context.Context, includeHistoricalRooms bool) (engine.Input, error) {
	var in engine.Input
	grid, err := s.GetTimeGrid(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return in, ErrNoTimeGrid
	}
	if err != nil {
		return in, fmt.Errorf("load grid: %w", err)
	}
	in.Grid = domain.Grid{Days: uint8(grid.Days), PeriodsPerDay: uint8(grid.PeriodsPerDay)}

	steps := []func(context.Context, *engine.Input) error{
		s.loadOrganizations, s.loadBuildings,
		func(ctx context.Context, in *engine.Input) error { return s.loadRooms(ctx, in, includeHistoricalRooms) },
		s.loadTeachers, s.loadGroups, s.loadDisciplines, s.loadLessons, s.loadExternalPE,
	}
	for _, step := range steps {
		if err := step(ctx, &in); err != nil {
			return in, err
		}
	}
	return in, nil
}

func (s *Store) loadOrganizations(ctx context.Context, in *engine.Input) error {
	faculties, err := s.ListFaculties(ctx)
	if err != nil {
		return fmt.Errorf("load faculties: %w", err)
	}
	for _, x := range faculties {
		in.Faculties = append(in.Faculties, domain.Faculty{Key: x.Key, Name: x.Name})
	}
	departments, err := s.ListDepartments(ctx)
	if err != nil {
		return fmt.Errorf("load departments: %w", err)
	}
	for _, x := range departments {
		in.Departments = append(in.Departments, domain.Department{Key: x.Key, Name: x.Name, FacultyKey: x.FacultyKey.String})
	}
	aliases, err := s.ListDepartmentAliases(ctx)
	if err != nil {
		return fmt.Errorf("load department aliases: %w", err)
	}
	for _, x := range aliases {
		in.DepartmentAliases = append(in.DepartmentAliases, domain.DepartmentAlias{DepartmentKey: x.DepartmentKey, Alias: x.Alias, Normalized: x.Normalized, Verified: x.Verified})
	}
	return nil
}

func (s *Store) loadBuildings(ctx context.Context, in *engine.Input) error {
	rows, err := s.ListBuildings(ctx)
	if err != nil {
		return fmt.Errorf("load buildings: %w", err)
	}
	for _, b := range rows {
		in.Buildings = append(in.Buildings, engine.Building{ID: domain.BuildingID(b.ID), Name: b.Name})
	}
	return nil
}

func (s *Store) loadRooms(ctx context.Context, in *engine.Input, includeHistoricalRooms bool) error {
	rows, err := s.ListRoomDepartments(ctx)
	if err != nil {
		return fmt.Errorf("load rooms: %w", err)
	}
	avail, err := s.ListRoomAvailability(ctx)
	if err != nil {
		return fmt.Errorf("load room availability: %w", err)
	}
	byRoom := map[int64][]engine.SlotAvailability{}
	for _, a := range avail {
		sa, err := slotAvailability(a.Day, a.Period, a.Parity, a.Status)
		if err != nil {
			return fmt.Errorf("room %d: %w", a.RoomID, err)
		}
		byRoom[a.RoomID] = append(byRoom[a.RoomID], sa)
	}
	for _, r := range rows {
		if !includeHistoricalRooms && !roomingest.IsSchedulable(r.SourceStatus, int(r.Capacity)) {
			continue
		}
		in.Rooms = append(in.Rooms, engine.RoomInput{
			DepartmentKeys: r.DepartmentKeys, Shared: r.Shared,
			ID: domain.RoomID(r.ID), Name: r.Name, Building: domain.BuildingID(r.BuildingID),
			Type: r.RoomType, Equipment: r.Equipment, Capacity: int(r.Capacity), Avail: byRoom[r.ID],
		})
	}
	return nil
}

func (s *Store) loadTeachers(ctx context.Context, in *engine.Input) error {
	rows, err := s.ListTeachers(ctx)
	if err != nil {
		return fmt.Errorf("load teachers: %w", err)
	}
	blocks, err := s.ListDatedTeacherBlocks(ctx)
	if err != nil {
		return fmt.Errorf("load dated teacher blocks: %w", err)
	}
	byTeacherDate := make(map[int64][]engine.DatedTeacherBlock)
	for _, block := range blocks {
		byTeacherDate[block.TeacherID] = append(byTeacherDate[block.TeacherID], engine.DatedTeacherBlock{Date: block.Date, Period: uint8(block.Period)})
	}
	assignments, err := s.ListTeacherDepartments(ctx)
	if err != nil {
		return fmt.Errorf("load teacher departments: %w", err)
	}
	departmentsByTeacher := map[int64][]string{}
	for _, x := range assignments {
		departmentsByTeacher[x.TeacherID] = append(departmentsByTeacher[x.TeacherID], x.DepartmentKey)
	}
	avail, err := s.ListTeacherAvailability(ctx)
	if err != nil {
		return fmt.Errorf("load teacher availability: %w", err)
	}
	byTeacher := map[int64][]engine.SlotAvailability{}
	for _, a := range avail {
		sa, err := slotAvailability(a.Day, a.Period, a.Parity, a.Status)
		if err != nil {
			return fmt.Errorf("teacher %d: %w", a.TeacherID, err)
		}
		byTeacher[a.TeacherID] = append(byTeacher[a.TeacherID], sa)
	}
	externalBlocks, err := s.ListExternalTeacherBlocks(ctx)
	if err != nil {
		return fmt.Errorf("load external teacher blocks: %w", err)
	}
	for _, block := range externalBlocks {
		sa, err := slotAvailability(block.Day, block.Period, db.ParityEvery, db.AvailabilityUnavailable)
		if err != nil {
			return err
		}
		byTeacher[block.TeacherID] = append(byTeacher[block.TeacherID], sa)
	}
	for _, t := range rows {
		name := strings.TrimSpace(t.ShortName)
		if name == "" {
			name = strings.TrimSpace(t.FullName)
		}
		in.Teachers = append(in.Teachers, engine.TeacherInput{
			ID: domain.TeacherID(t.ID), Name: name, Avail: byTeacher[t.ID], DatedBlocks: byTeacherDate[t.ID], DepartmentKeys: departmentsByTeacher[t.ID],
		})
	}
	return nil
}

func (s *Store) loadGroups(ctx context.Context, in *engine.Input) error {
	rows, err := s.ListGroups(ctx)
	if err != nil {
		return fmt.Errorf("load groups: %w", err)
	}
	for _, g := range rows {
		in.Groups = append(in.Groups, engine.Group{Course: int(g.Course), StudyForm: g.StudyForm, EducationLevel: g.EducationLevel, Program: g.Program, Faculty: g.Faculty, DepartmentKey: g.DepartmentKey, CalendarKey: g.CalendarKey, VUCDay: g.VucDay, VUCDayNote: g.VucDayNote, ID: domain.GroupID(g.ID), Name: g.Name, Size: int(g.Size)})
	}
	subs, err := s.ListSubgroups(ctx)
	if err != nil {
		return fmt.Errorf("load subgroups: %w", err)
	}
	for _, sg := range subs {
		in.Subgroups = append(in.Subgroups, engine.SubgroupInput{
			Group: domain.GroupID(sg.GroupID), Division: sg.Division, Part: uint8(sg.Part), Size: int(sg.Size),
		})
	}
	return nil
}

func (s *Store) loadDisciplines(ctx context.Context, in *engine.Input) error {
	rows, err := s.ListDisciplines(ctx)
	if err != nil {
		return fmt.Errorf("load disciplines: %w", err)
	}
	for _, d := range rows {
		in.Disciplines = append(in.Disciplines, engine.Discipline{ID: domain.DisciplineID(d.ID), Name: d.Name})
	}
	return nil
}

func (s *Store) loadLessons(ctx context.Context, in *engine.Input) error {
	items, err := s.ListCurriculumItems(ctx)
	if err != nil {
		return fmt.Errorf("load curriculum: %w", err)
	}
	byID := make(map[int64]db.CurriculumItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	extra, err := s.ListAdditionalTeachers(ctx)
	if err != nil {
		return fmt.Errorf("load teacher teams: %w", err)
	}
	teams := map[int64][]domain.TeacherID{}
	for _, m := range extra {
		id := m.CurriculumItemID
		if teams[id] == nil {
			teams[id] = []domain.TeacherID{domain.TeacherID(byID[id].TeacherID)}
		}
		teams[id] = append(teams[id], domain.TeacherID(m.TeacherID))
	}
	aud, err := s.ListCurriculumAudience(ctx)
	if err != nil {
		return fmt.Errorf("load audience: %w", err)
	}
	audience := map[int64]domain.Audience{}
	for _, a := range aud {
		audience[a.CurriculumItemID] = append(audience[a.CurriculumItemID], domain.Member{
			Group: domain.GroupID(a.GroupID), Division: a.Division, Part: uint8(a.Part),
		})
	}
	lessons, err := s.ListLessons(ctx)
	if err != nil {
		return fmt.Errorf("load lessons: %w", err)
	}
	for _, l := range lessons {
		it := byID[l.CurriculumItemID]
		var preferred []domain.PreferredSlot
		if err := json.Unmarshal(it.PreferredSlots, &preferred); err != nil {
			return fmt.Errorf("invalid stored curriculum preferences: %w", err)
		}
		in.Lessons = append(in.Lessons, engine.LessonInput{
			ID: domain.LessonID(l.ID), Item: it.ID, PreferredSlots: preferred, DisplayRoom: it.DisplayRoom, DepartmentKey: it.DepartmentKey.String, Discipline: domain.DisciplineID(it.DisciplineID),
			Kind: string(it.Kind), Teacher: domain.TeacherID(it.TeacherID), TeacherIDs: teams[it.ID], Audience: audience[it.ID],
			SemesterHours: int(it.SemesterHours.Int32), Sequence: int(l.Seq), Biweekly: l.Biweekly, DraftReserve: l.DraftReserve, RoomType: it.RoomType, LocationKind: domain.LocationKind(it.LocationKind), RequiredEquipment: it.RequiredEquipment,
		})
	}
	return nil
}

// LoadSchedule reads the assignments of a stored schedule into a new engine schedule.
func (s *Store) LoadSchedule(ctx context.Context, p *engine.Problem, scheduleID int64) (*engine.Schedule, error) {
	row, err := s.GetScheduleIncludingDraft(ctx, scheduleID)
	if err != nil {
		return nil, err
	}
	if row.Archived {
		_, sch, _, err := s.ReadSchedule(ctx, scheduleID)
		return sch, err
	}
	return LoadSchedule(ctx, s.Queries, p, scheduleID)
}

// LoadSchedule reads a schedule through q, e.g. inside a transaction.
func LoadSchedule(ctx context.Context, q *db.Queries, p *engine.Problem, scheduleID int64) (*engine.Schedule, error) {
	sch := engine.NewSchedule(p)
	row, err := q.GetScheduleIncludingDraft(ctx, scheduleID)
	if err != nil {
		return nil, err
	}
	rawHistory, historyErr := q.GetScheduleHistoryPreferences(ctx, scheduleID)
	if historyErr == nil {
		if err := json.Unmarshal(rawHistory, &sch.HistoricalPreferences); err != nil {
			return nil, fmt.Errorf("read historical preferences for schedule %d: %w", scheduleID, err)
		}
	} else if !errors.Is(historyErr, pgx.ErrNoRows) {
		return nil, historyErr
	}
	if len(row.TeachingCalendar) > 0 {
		var snapshot engine.SemesterSnapshot
		if err := json.Unmarshal(row.TeachingCalendar, &snapshot); err != nil {
			return nil, err
		}
		sch.Semester, err = engine.BuildSemester(p, snapshot.Config)
		if err != nil {
			return nil, err
		}
		sch.Semester.MoreDays = snapshot.MoreDays
		sch.MissingReasons = snapshot.MissingReasons
	}
	compacted, compactErr := q.GetCompactedScheduleState(ctx, scheduleID)
	if compactErr == nil {
		if err := restoreCompactedSchedule(sch, p, compacted); err != nil {
			return nil, fmt.Errorf("restore compacted schedule %d: %w", scheduleID, err)
		}
		return sch, nil
	}
	if !errors.Is(compactErr, pgx.ErrNoRows) {
		return nil, fmt.Errorf("load compacted schedule %d: %w", scheduleID, compactErr)
	}
	if row.Archived {
		raw, err := q.GetArchivedAssignments(ctx, scheduleID)
		if err != nil {
			return nil, err
		}
		var placements []engine.Assignment
		if err = json.Unmarshal(raw, &placements); err != nil {
			return nil, err
		}
		if len(placements) != len(p.Lessons) {
			return nil, errors.New("archive input size mismatch")
		}
		for i, a := range placements {
			if a.Placed {
				if err := sch.Set(int32(i), a); err != nil {
					return nil, err
				}
			}
		}
		return sch, nil
	}
	rows, err := q.ListAssignments(ctx, scheduleID)
	if err != nil {
		return nil, fmt.Errorf("load assignments: %w", err)
	}
	for _, a := range rows {
		l, ok := p.LessonIndex(domain.LessonID(a.LessonID))
		if !ok {
			return nil, fmt.Errorf("assignment for unknown lesson %d", a.LessonID)
		}
		room := engine.None
		if a.RoomID.Valid {
			r, ok := p.RoomIndex(domain.RoomID(a.RoomID.Int64))
			if !ok {
				return nil, fmt.Errorf("%w: %d", errAssignmentRoomNotInInput, a.RoomID.Int64)
			}
			room = r
		}
		slot, err := toSlot(a.Day, a.Period, a.Parity)
		if err != nil {
			return nil, err
		}
		placement := engine.Assignment{Placed: true, Slot: slot, Room: room, Pinned: a.Pinned}
		if a.Weeks != 0 {
			placement.Duration, placement.Weeks, placement.AlternatingWith = uint8(a.Duration), uint64(a.Weeks), domain.LessonID(a.AlternatingWith.Int64)
		}
		if err := sch.Set(l, placement); err != nil {
			return nil, fmt.Errorf("lesson %d: %w", a.LessonID, err)
		}
	}
	return sch, nil
}

type compactedPlacement struct {
	Day             int    `json:"day"`
	Period          int    `json:"period"`
	Parity          string `json:"parity"`
	RoomID          *int64 `json:"room_id"`
	Pinned          bool   `json:"pinned"`
	Duration        int    `json:"duration"`
	Weeks           uint64 `json:"weeks"`
	AlternatingWith int64  `json:"alternating_with"`
}

func restoreCompactedSchedule(sch *engine.Schedule, p *engine.Problem, raw []byte) error {
	var placements map[string]compactedPlacement
	if err := json.Unmarshal(raw, &placements); err != nil {
		return err
	}
	for lessonID, placement := range placements {
		id, err := strconv.ParseInt(lessonID, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid lesson ID %q: %w", lessonID, err)
		}
		lesson, ok := p.LessonIndex(domain.LessonID(id))
		if !ok {
			return fmt.Errorf("state references unknown lesson %d", id)
		}
		parity, err := domain.ParseParity(placement.Parity)
		if err != nil {
			return fmt.Errorf("lesson %d parity: %w", id, err)
		}
		room := engine.None
		if placement.RoomID != nil {
			var found bool
			room, found = p.RoomIndex(domain.RoomID(*placement.RoomID))
			if !found {
				return fmt.Errorf("lesson %d: %w: %d", id, errAssignmentRoomNotInInput, *placement.RoomID)
			}
		}
		a := engine.Assignment{
			Placed: true,
			Slot:   domain.Slot{Day: domain.Day(placement.Day), Period: uint8(placement.Period), Parity: parity},
			Room:   room, Pinned: placement.Pinned, Duration: uint8(placement.Duration),
			Weeks: placement.Weeks, AlternatingWith: domain.LessonID(placement.AlternatingWith),
		}
		if err := sch.Set(lesson, a); err != nil {
			return fmt.Errorf("lesson %d: %w", id, err)
		}
	}
	return nil
}

func toSlot(day, period int16, parity db.Parity) (domain.Slot, error) {
	par, err := domain.ParseParity(string(parity))
	if err != nil {
		return domain.Slot{}, err
	}
	return domain.Slot{Day: domain.Day(day), Period: uint8(period), Parity: par}, nil
}

func slotAvailability(day, period int16, parity db.Parity, status db.Availability) (engine.SlotAvailability, error) {
	slot, err := toSlot(day, period, parity)
	if err != nil {
		return engine.SlotAvailability{}, err
	}
	var st engine.Availability
	switch status {
	case db.AvailabilityUnavailable:
		st = engine.Unavailable
	case db.AvailabilityUndesired:
		st = engine.Undesired
	case db.AvailabilityPreferred:
		st = engine.Preferred
	default:
		return engine.SlotAvailability{}, fmt.Errorf("unknown availability %q", status)
	}
	return engine.SlotAvailability{Slot: slot, Status: st}, nil
}
