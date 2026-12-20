package seed_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

var tables = []string{
	"periods", "buildings", "room_types", "rooms", "groups", "subgroups", "teachers", "disciplines",
	"teacher_availability", "room_availability", "curriculum_items", "curriculum_audience", "lessons",
}

func tableCounts(ctx context.Context, t *testing.T, s *store.Store) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, table := range tables {
		var n int
		if err := s.Pool().QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		out[table] = n
	}
	return out
}

func TestLoadIsIdempotent(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	d := seed.Build()

	// A schedule left from earlier work must not block the reload.
	if _, err := s.CreateSchedule(ctx, "old"); err != nil {
		t.Fatal(err)
	}

	first, err := seed.Load(ctx, s, d)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	after1 := tableCounts(ctx, t, s)
	user, err := s.CreateUser(ctx, db.CreateUserParams{
		Login: "demo-admin", PasswordHash: "test-hash", Role: db.UserRoleAdmin, DisplayName: "Demo admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx,
		"UPDATE users SET group_id = 1, teacher_id = 1 WHERE id = $1", user.ID,
	); err != nil {
		t.Fatal(err)
	}
	second, err := seed.Load(ctx, s, d)
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	after2 := tableCounts(ctx, t, s)

	if first != second || first != d.Counts() {
		t.Fatalf("counts differ: %+v / %+v / %+v", first, second, d.Counts())
	}
	if !reflect.DeepEqual(after1, after2) {
		t.Fatalf("row counts changed after reload:\n%v\n%v", after1, after2)
	}
	want := map[string]int{
		"periods": first.Periods, "buildings": first.Buildings, "room_types": first.RoomTypes,
		"rooms": first.Rooms, "groups": first.Groups, "subgroups": first.Subgroups,
		"teachers": first.Teachers, "disciplines": first.Disciplines,
		"teacher_availability": first.TeacherAvailability, "room_availability": first.RoomAvailability,
		"curriculum_items": first.CurriculumItems, "curriculum_audience": first.CurriculumAudience,
		"lessons": first.Lessons,
	}
	if !reflect.DeepEqual(after2, want) {
		t.Fatalf("row counts = %v, want %v", after2, want)
	}

	var schedules, dupTeachers, maxGroupID, audits int
	pool := s.Pool()
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schedules").Scan(&schedules); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM (SELECT full_name FROM teachers GROUP BY full_name HAVING count(*) > 1) x",
	).Scan(&dupTeachers); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT max(id) FROM groups").Scan(&maxGroupID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM audit_log WHERE actor_type = 'human' AND actor_id = 'seed' AND entity = 'dataset'",
	).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if schedules != 0 || dupTeachers != 0 || maxGroupID != len(d.Groups) || audits != 2 {
		t.Fatalf("schedules=%d duplicate teachers=%d max group id=%d audit rows=%d",
			schedules, dupTeachers, maxGroupID, audits)
	}
	var persistedUsers, nullBindings int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE id = $1", user.ID).Scan(&persistedUsers); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM users WHERE id = $1 AND group_id IS NULL AND teacher_id IS NULL", user.ID,
	).Scan(&nullBindings); err != nil {
		t.Fatal(err)
	}
	if persistedUsers != 1 || nullBindings != 1 {
		t.Fatalf("seed reload affected users: persisted=%d with cleared entity bindings=%d", persistedUsers, nullBindings)
	}

	var weekly, biweekly int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FILTER (WHERE NOT biweekly), count(*) FILTER (WHERE biweekly) FROM lessons",
	).Scan(&weekly, &biweekly); err != nil {
		t.Fatal(err)
	}
	var wantWeekly, wantBiweekly int
	for _, it := range d.Items {
		wantWeekly += it.Weekly
		wantBiweekly += it.Biweekly
	}
	if weekly != wantWeekly || biweekly != wantBiweekly {
		t.Fatalf("lessons weekly/biweekly = %d/%d, want %d/%d", weekly, biweekly, wantWeekly, wantBiweekly)
	}
}

func TestEquipmentSurvivesLoad(t *testing.T) {
	s := storetest.New(t)
	d := seed.Build()
	d.Items[0].RequiredEquipment = []string{"Проектор"}
	room := -1
	for i, r := range d.Rooms {
		if r.Type == d.Items[0].RoomType {
			room = i
			d.Rooms[i].Equipment = []string{"проектор"}
			break
		}
	}
	if room < 0 {
		t.Fatal("missing demo room")
	}
	if _, err := seed.Load(t.Context(), s, d); err != nil {
		t.Fatal(err)
	}
	p, err := s.LoadProblem(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	l := p.Lessons[0]
	if len(l.RequiredEquipment) != 1 || len(l.Rooms) != 1 || p.Rooms[l.Rooms[0]].Name != d.Rooms[room].Name {
		t.Fatalf("unexpected equipment after load: %v, rooms %v", l.RequiredEquipment, l.Rooms)
	}
}

func TestGroupEducationLoad(t *testing.T) {
	s := storetest.New(t)
	p := seed.PortableFromDataset(seed.Build(), "synthetic")
	first := &p.Groups[0]
	first.Course = 0
	first.StudyForm = "очн-заочн"
	first.EducationLevel = "специалитет"
	first.Faculty = "F"
	first.DepartmentKey = "dept"
	first.CalendarKey = "term"
	first.Program = "P"
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var decoded seed.PortableDataset
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	d, err := decoded.ToDataset()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Load(t.Context(), s, d); err != nil {
		t.Fatal(err)
	}
	problem, err := s.LoadProblem(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(problem.Groups, func(g engine.Group) bool { return g.Name == first.Key })
	if idx < 0 {
		t.Fatal("missing imported group")
	}
	g := problem.Groups[idx]
	if g.Name != first.Key || g.StudyForm != "part_time" || g.EducationLevel != "specialist" || g.Course != 0 || g.Program != "P" || g.Faculty != "F" || g.CalendarKey != "term" || g.DepartmentKey != "dept" {
		t.Fatalf("metadata lost: %+v", g)
	}
	subs, err := s.ListSubgroups(t.Context())
	if err != nil || len(subs) != len(p.Subgroups) {
		t.Fatalf("subgroups: %d, err=%v", len(subs), err)
	}
	for i, sub := range subs {
		want := p.Subgroups[i]
		if sub.Division != want.Division || int(sub.Part) != int(want.Part) || int(sub.Size) != int(want.Size) {
			t.Fatalf("subgroup changed at %d", i)
		}
	}
}
