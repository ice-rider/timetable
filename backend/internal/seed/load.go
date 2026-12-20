package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// Actor is the audit actor of a seed load.
var Actor = store.Actor{Type: db.ActorTypeHuman, ID: "seed"}

// ErrScenarioHistoryExists prevents the destructive demo seed reset from removing
// schedules that immutable scenario versions may reference.
var ErrScenarioHistoryExists = errors.New("seed replacement is blocked by immutable scenario history")

// Counts is the number of rows the seed writes per table.
type Counts struct {
	Periods             int `json:"periods"`
	Buildings           int `json:"buildings"`
	RoomTypes           int `json:"room_types"`
	Rooms               int `json:"rooms"`
	Groups              int `json:"groups"`
	Subgroups           int `json:"subgroups"`
	Teachers            int `json:"teachers"`
	Disciplines         int `json:"disciplines"`
	TeacherAvailability int `json:"teacher_availability"`
	RoomAvailability    int `json:"room_availability"`
	CurriculumItems     int `json:"curriculum_items"`
	CurriculumAudience  int `json:"curriculum_audience"`
	Lessons             int `json:"lessons"`
}

// Counts returns the number of rows the dataset produces per table.
func (d *Dataset) Counts() Counts {
	aud := 0
	for _, it := range d.Items {
		aud += len(it.Audience)
	}
	return Counts{
		Periods:             len(d.Periods),
		Buildings:           len(d.Buildings),
		RoomTypes:           len(d.RoomTypes),
		Rooms:               len(d.Rooms),
		Groups:              len(d.Groups),
		Subgroups:           len(d.Subgroups),
		Teachers:            len(d.Teachers),
		Disciplines:         len(d.Disciplines),
		TeacherAvailability: len(d.TeacherAvail),
		RoomAvailability:    len(d.RoomAvail),
		CurriculumItems:     len(d.Items),
		CurriculumAudience:  aud,
		Lessons:             d.LessonCount(),
	}
}

// Load replaces all reference data, curriculum, lessons and schedules with the dataset in one
// transaction, together with one audit row. It refuses to reset while immutable scenario history
// exists. Without scenario history, repeating a load yields the same rows and IDs, so it is idempotent.
func Load(ctx context.Context, s *store.Store, d *Dataset) (Counts, error) {
	return LoadAs(ctx, s, d, Actor)
}

// LoadAs replaces the demo data and records the supplied authenticated actor.
func LoadAs(ctx context.Context, s *store.Store, d *Dataset, actor store.Actor) (Counts, error) {
	counts := d.Counts()
	change := store.Change{
		Entity:   "dataset",
		EntityID: "replace",
		After:    counts,
		Reason:   "load dataset (replaces reference data, curriculum and schedules)",
	}
	_, err := s.WithAudit(ctx, actor, change, func(q *db.Queries, tx pgx.Tx, _ *store.Change) error {
		var hasHistory bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM planning_versions)`).Scan(&hasHistory); err != nil {
			return fmt.Errorf("check immutable scenario history: %w", err)
		}
		if hasHistory {
			return ErrScenarioHistoryExists
		}
		if err := q.SetActiveDataset(ctx, pgtype.Int8{}); err != nil {
			return err
		}
		cleanup := []struct {
			name string
			run  func() error
		}{
			{"timetable data", func() error { return q.TruncateSeedData(ctx) }},
			{"groups", func() error { return q.DeleteSeedGroups(ctx) }},
			{"teachers", func() error { return q.DeleteSeedTeachers(ctx) }},
			{"disciplines", func() error { return q.DeleteSeedDisciplines(ctx) }},
			{"group identities", func() error { return q.ResetSeedGroupIDs(ctx) }},
			{"subgroup identities", func() error { return q.ResetSeedSubgroupIDs(ctx) }},
			{"teacher identities", func() error { return q.ResetSeedTeacherIDs(ctx) }},
			{"discipline identities", func() error { return q.ResetSeedDisciplineIDs(ctx) }},
		}
		for _, step := range cleanup {
			if err := step.run(); err != nil {
				return fmt.Errorf("clear %s: %w", step.name, err)
			}
		}
		return insert(ctx, q, d)
	})
	if err != nil {
		return Counts{}, fmt.Errorf("seed: %w", err)
	}
	return counts, nil
}

func insert(ctx context.Context, q *db.Queries, d *Dataset) error {
	if _, err := q.UpsertTimeGrid(ctx, db.UpsertTimeGridParams{
		Days: int16(d.Days), PeriodsPerDay: int16(d.PeriodsPerDay),
	}); err != nil {
		return fmt.Errorf("time grid: %w", err)
	}
	for _, p := range d.Periods {
		if _, err := q.UpsertPeriod(ctx, db.UpsertPeriodParams{
			Number:   int16(p.Number),
			StartsAt: clock(p.Start),
			EndsAt:   clock(p.End),
		}); err != nil {
			return fmt.Errorf("period %d: %w", p.Number, err)
		}
	}
	for _, rt := range d.RoomTypes {
		if _, err := q.UpsertRoomType(ctx, db.UpsertRoomTypeParams{Code: rt.Code, Name: rt.Name}); err != nil {
			return fmt.Errorf("room type %s: %w", rt.Code, err)
		}
	}

	buildings := make([]int64, len(d.Buildings))
	for i, b := range d.Buildings {
		row, err := q.CreateBuilding(ctx, db.CreateBuildingParams{Name: b.Name, Address: b.Address})
		if err != nil {
			return fmt.Errorf("building %s: %w", b.Name, err)
		}
		buildings[i] = row.ID
	}
	rooms := make([]int64, len(d.Rooms))
	for i, r := range d.Rooms {
		row, err := q.CreateRoom(ctx, db.CreateRoomParams{
			BuildingID: buildings[r.Building], Name: r.Name, RoomType: r.Type, Capacity: int32(r.Capacity),
		})
		if err != nil {
			return fmt.Errorf("room %s: %w", r.Name, err)
		}
		rooms[i] = row.ID
		if r.SourceDepartment != "" || r.SourceFloor != "" || r.SourceStatus != "" {
			if err := q.SetRoomSource(ctx, db.SetRoomSourceParams{ID: row.ID, SourceDepartment: r.SourceDepartment, SourceFloor: r.SourceFloor, SourceStatus: r.SourceStatus}); err != nil {
				return fmt.Errorf("room source metadata: %w", err)
			}
		}
		if len(r.Equipment) > 0 {
			if err := q.SetRoomEquipment(ctx, db.SetRoomEquipmentParams{ID: row.ID, Equipment: r.Equipment}); err != nil {
				return fmt.Errorf("room equipment: %w", err)
			}
		}
	}
	groups := make([]int64, len(d.Groups))
	for i, g := range d.Groups {
		row, err := q.CreateGroup(ctx, db.CreateGroupParams{StudyForm: g.StudyForm, EducationLevel: g.EducationLevel, Program: g.Program, Faculty: g.Faculty, DepartmentKey: g.DepartmentKey, CalendarKey: g.CalendarKey, VucDay: g.VUCDay, VucDayNote: g.VUCDayNote, Name: g.Name, Course: int16(g.Course), Size: int32(g.Size)})
		if err != nil {
			return fmt.Errorf("group %s: %w", g.Name, err)
		}
		groups[i] = row.ID
	}
	for _, sg := range d.Subgroups {
		if _, err := q.CreateSubgroup(ctx, db.CreateSubgroupParams{
			GroupID: groups[sg.Group], Division: sg.Division, Part: int16(sg.Part), Size: int32(sg.Size),
		}); err != nil {
			return fmt.Errorf("subgroup %s/%s/%d: %w", d.Groups[sg.Group].Name, sg.Division, sg.Part, err)
		}
	}
	teachers := make([]int64, len(d.Teachers))
	for i, t := range d.Teachers {
		row, err := q.CreateTeacher(ctx, db.CreateTeacherParams{FullName: t.FullName, ShortName: t.ShortName})
		if err != nil {
			return fmt.Errorf("teacher %s: %w", t.FullName, err)
		}
		teachers[i] = row.ID
	}
	disciplines := make([]int64, len(d.Disciplines))
	for i, name := range d.Disciplines {
		row, err := q.CreateDiscipline(ctx, name)
		if err != nil {
			return fmt.Errorf("discipline %s: %w", name, err)
		}
		disciplines[i] = row.ID
	}
	for _, a := range d.TeacherAvail {
		if err := q.SetTeacherAvailability(ctx, db.SetTeacherAvailabilityParams{
			TeacherID: teachers[a.Teacher], Day: int16(a.Day), Period: int16(a.Period), Parity: a.Parity, Status: a.Status,
		}); err != nil {
			return fmt.Errorf("teacher availability: %w", err)
		}
	}
	for _, block := range d.ExternalTeacherBlocks {
		if err := q.AddExternalTeacherBlock(ctx, db.AddExternalTeacherBlockParams{TeacherID: teachers[block.Teacher], Day: int16(block.Day), Period: int16(block.Period)}); err != nil {
			return fmt.Errorf("external teacher availability: %w", err)
		}
	}
	for _, pe := range d.ExternalPE {
		ids := make([]int64, 0, len(pe.Teachers))
		for _, teacher := range pe.Teachers {
			ids = append(ids, teachers[teacher])
		}
		if err := q.AddExternalPE(ctx, db.ExternalPE{
			SourceID: pe.SourceID, Sheet: pe.Sheet, Row: pe.Row, GroupID: groups[pe.Group],
			Division: pe.Division, Part: int16(pe.Part), Day: int16(pe.Day), DeclaredPeriod: int16(pe.DeclaredPeriod),
			StartMinute: int16(pe.StartMinute), EndMinute: int16(pe.EndMinute), Weeks: int64(pe.Weeks), TeacherIDs: ids,
		}); err != nil {
			return fmt.Errorf("external OFP block: %w", err)
		}
	}
	for _, a := range d.RoomAvail {
		if err := q.SetRoomAvailability(ctx, db.SetRoomAvailabilityParams{
			RoomID: rooms[a.Room], Day: int16(a.Day), Period: int16(a.Period), Parity: a.Parity, Status: a.Status,
		}); err != nil {
			return fmt.Errorf("room availability: %w", err)
		}
	}

	noRoomTypeReady := false
	for _, it := range d.Items {
		locationKind := domain.LocationKind(it.LocationKind).Effective()
		if !locationKind.Valid() {
			return fmt.Errorf("curriculum item has invalid location kind %q", it.LocationKind)
		}
		roomType := it.RoomType
		if roomType == "" {
			if locationKind == domain.PhysicalRoom {
				return fmt.Errorf("physical room curriculum item requires a room type")
			}
			if !noRoomTypeReady {
				if _, err := q.UpsertRoomType(ctx, db.UpsertRoomTypeParams{Code: "no_room", Name: "Без аудитории"}); err != nil {
					return fmt.Errorf("create no-room type: %w", err)
				}
				noRoomTypeReady = true
			}
			roomType = "no_room"
		}
		row, err := q.CreateCurriculumItem(ctx, db.CreateCurriculumItemParams{
			DepartmentKey: pgtype.Text{String: it.DepartmentKey, Valid: it.DepartmentKey != ""},
			DisciplineID:  disciplines[it.Discipline],
			Kind:          it.Kind,
			TeacherID:     teachers[it.Teacher],
			RoomType:      roomType,
			WeeklyCount:   int16(it.Weekly),
			BiweeklyCount: int16(it.Biweekly),
		})
		if err != nil {
			return fmt.Errorf("curriculum item %s: %w", d.Disciplines[it.Discipline], err)
		}
		if len(it.PreferredSlots) > 0 || it.DisplayRoom != "" {
			preferred, err := json.Marshal(it.PreferredSlots)
			if err != nil {
				return err
			}
			if err = q.SetCurriculumPreferences(ctx, db.SetCurriculumPreferencesParams{ID: row.ID, PreferredSlots: preferred, DisplayRoom: it.DisplayRoom}); err != nil {
				return fmt.Errorf("curriculum preferences: %w", err)
			}
		}
		if len(it.RequiredEquipment) > 0 {
			if err := q.SetRequiredEquipment(ctx, db.SetRequiredEquipmentParams{ID: row.ID, RequiredEquipment: it.RequiredEquipment}); err != nil {
				return fmt.Errorf("required equipment: %w", err)
			}
		}
		if it.LocationKind != "" && locationKind != domain.PhysicalRoom {
			if err := q.SetLocationKind(ctx, db.SetLocationKindParams{ID: row.ID, LocationKind: string(locationKind)}); err != nil {
				return fmt.Errorf("set curriculum item location kind: %w", err)
			}
		}
		for pos, idx := range it.TeacherIDs {
			if pos == 0 {
				if idx != it.Teacher {
					return fmt.Errorf("inconsistent first teacher")
				}
				continue
			}
			if idx < 0 || idx >= len(teachers) {
				return fmt.Errorf("unknown team member")
			}
			if err := q.AddTeacher(ctx, db.AddTeacherParams{CurriculumItemID: row.ID, Position: int32(pos), TeacherID: teachers[idx]}); err != nil {
				return fmt.Errorf("load team: %w", err)
			}
		}
		if it.SemesterHours > 0 {
			if err := q.SetCurriculumSemesterHours(ctx, db.SetCurriculumSemesterHoursParams{ID: row.ID, SemesterHours: pgtype.Int4{Int32: int32(it.SemesterHours), Valid: true}}); err != nil {
				return err
			}
		}
		for _, m := range it.Audience {
			if err := q.AddCurriculumAudience(ctx, db.AddCurriculumAudienceParams{
				CurriculumItemID: row.ID, GroupID: groups[m.Group], Division: m.Division, Part: int16(m.Part),
			}); err != nil {
				return fmt.Errorf("curriculum audience: %w", err)
			}
		}
		required := RequiredLessonOccurrences(it, d.ExactWeeks)
		if it.DraftReserveOccurrences < 0 || it.DraftReserveOccurrences > 16 {
			return fmt.Errorf("invalid draft reserve occurrence count")
		}
		if it.DraftReserveOccurrences != 0 && !d.ExactWeeks {
			return fmt.Errorf("draft reserve occurrences require an exact-week dataset")
		}
		for seq := 1; seq <= required+it.DraftReserveOccurrences; seq++ {
			if _, err := q.CreateLesson(ctx, db.CreateLessonParams{
				CurriculumItemID: row.ID, Seq: int16(seq), Biweekly: seq > it.Weekly && seq <= required, DraftReserve: seq > required,
			}); err != nil {
				return fmt.Errorf("lesson: %w", err)
			}
		}
	}
	return nil
}

// clock converts minutes since midnight to a SQL time.
func clock(minutes int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(minutes) * 60 * 1_000_000, Valid: true}
}
