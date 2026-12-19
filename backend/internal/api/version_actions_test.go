package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5/pgtype"
)

type restoreAPIFixture struct {
	api             *testAPI
	scenario        scenarioDTO
	sourceVersion   int64
	currentVersion  int64
	sourceSchedule  int64
	currentSchedule int64
	firstLesson     int64
}

func makeRestoreAPIFixture(t *testing.T) restoreAPIFixture {
	t.Helper()
	a := newTestAPI(t)
	source := seed.PortableDataset{
		Format: seed.PortableFormat, Version: seed.PortableVersion, SemesterWeeks: 2,
		TimeGrid: seed.PortableTimeGrid{Days: 2, PeriodsPerDay: 2},
		Periods: []seed.PortablePeriod{
			{Number: 1, Start: "08:00", End: "09:30"},
			{Number: 2, Start: "09:40", End: "11:10"},
		},
		Groups:      []seed.PortableGroup{{Key: "synthetic-group", Course: 1, Size: 10, StudyForm: "full_time"}},
		Teachers:    []seed.PortableTeacher{{Key: "teacher", FullName: "Synthetic Teacher"}},
		Disciplines: []seed.PortableDiscipline{{Key: "course-1", Name: "One"}, {Key: "course-2", Name: "Two"}},
	}
	for _, d := range source.Disciplines {
		source.CurriculumItems = append(source.CurriculumItems, seed.PortableCurriculumItem{
			Discipline: d.Key, Kind: db.LessonKindLecture, Teacher: "teacher", LocationKind: "online",
			SemesterHours: 2, Audience: []seed.PortableAudience{{Group: source.Groups[0].Key}},
		})
	}
	data := importPortable(t, a, source, "Synthetic restore period")
	profile := createScenarioTestWeightProfile(t, a, "Synthetic restore weights", 1)
	sc := postScenario(t, a, http.StatusCreated, scenarioRequest("restore-fixture", "Restore", data.DatasetVersionID, profile, 1))
	lessons, err := a.st.ListLessons(t.Context())
	if err != nil || len(lessons) != 2 || !lessons[0].Biweekly || !lessons[1].Biweekly {
		t.Fatalf("unexpected synthetic lesson projection: %v, %v", lessons, err)
	}
	schedule := func(name string, day int16) int64 {
		t.Helper()
		row, err := a.st.CreateSchedule(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.st.Pool().Exec(t.Context(), "UPDATE schedules SET dataset_version_id=$2 WHERE id=$1", row.ID, data.DatasetVersionID); err != nil {
			t.Fatal(err)
		}
		for i, lesson := range lessons {
			err := a.st.UpsertAssignment(t.Context(), db.UpsertAssignmentParams{
				ScheduleID: row.ID, LessonID: lesson.ID, Day: day, Period: int16(i + 1), Parity: db.ParityOdd,
				RoomID: pgtype.Int8{},
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		return row.ID
	}
	out := restoreAPIFixture{
		api: a, scenario: sc, firstLesson: lessons[0].ID,
		sourceSchedule: schedule("Synthetic source", 0), currentSchedule: schedule("Synthetic current", 1),
	}
	if err := a.st.Pool().QueryRow(t.Context(), `INSERT INTO planning_versions
		(scenario_id,parent_id,kind,layer,schedule_id,complete) VALUES($1,$2,'layer','full_time',$3,true) RETURNING id`,
		sc.ID, sc.RootVersionID, out.sourceSchedule).Scan(&out.sourceVersion); err != nil {
		t.Fatal(err)
	}
	if err := a.st.Pool().QueryRow(t.Context(), `INSERT INTO planning_versions
		(scenario_id,parent_id,kind,layer,schedule_id,complete) VALUES($1,$2,'manual','full_time',$3,true) RETURNING id`,
		sc.ID, out.sourceVersion, out.currentSchedule).Scan(&out.currentVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Pool().Exec(t.Context(), `UPDATE planning_layer_state SET parent_schedule_id=$2,
		current_version_id=$3,revision=7,current_layer='full_time_part_time' WHERE scenario_id=$1`,
		sc.ID, out.currentSchedule, out.currentVersion); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRestoreMakesNewVersionAndLeavesApprovalsAndScheduleIntact(t *testing.T) {
	f := makeRestoreAPIFixture(t)
	a := f.api
	base := fmt.Sprintf("/api/scenarios/%d", f.scenario.ID)
	path := fmt.Sprintf("%s/versions/%d/restore", base, f.sourceVersion)
	a.must(http.StatusOK, http.MethodPost, fmt.Sprintf("%s/versions/%d/approve", base, f.sourceVersion), nil)
	a.expectErr(http.StatusConflict, "restore_stale", http.MethodPost, path, map[string]int{"revision": 6})
	if denied := a.call(foreignScenarioAdminToken(t, a), http.MethodPost, path, map[string]int{"revision": 7}); denied.code != http.StatusNotFound {
		t.Fatalf("foreign restore = %d, want 404", denied.code)
	}
	var result planning.RestoreResult
	a.must(http.StatusCreated, http.MethodPost, path, map[string]int{"revision": 7}).decode(t, &result)
	if result.VersionID <= f.currentVersion || result.ScheduleID == f.sourceSchedule || result.ScheduleID == f.currentSchedule ||
		result.RestoredFromVersionID != f.sourceVersion || result.Revision != 8 || !result.Complete {
		t.Fatalf("restore did not create an independent snapshot: %+v", result)
	}
	for i, schedule := range []int64{f.sourceSchedule, f.currentSchedule, result.ScheduleID} {
		rows, err := a.st.ListAssignments(t.Context(), schedule)
		wantDay := int16(0)
		if i == 1 {
			wantDay = 1
		}
		if err != nil || len(rows) != 2 || rows[0].Day != wantDay || rows[1].Day != wantDay {
			t.Fatalf("schedule %d changed or was not cloned: %+v, %v", schedule, rows, err)
		}
	}
	var history []planning.Version
	a.must(http.StatusOK, http.MethodGet, base+"/history", nil).decode(t, &history)
	var originalApproved, restoredFound bool
	for _, v := range history {
		switch v.ID {
		case f.sourceVersion:
			originalApproved = v.Approved
		case result.VersionID:
			restoredFound = v.Kind == "restore" && !v.Approved && v.ParentID != nil && *v.ParentID == f.currentVersion &&
				v.RestoredFromVersionID != nil && *v.RestoredFromVersionID == f.sourceVersion
		}
	}
	if !originalApproved || !restoredFound {
		t.Fatalf("restore provenance or original approval missing: %+v", history)
	}
	a.expectErr(http.StatusConflict, "restore_stale", http.MethodPost, path, map[string]int{"revision": 7})
	a.expectErr(http.StatusConflict, "layer_result_missing", http.MethodPost, base+"/layers/advance", map[string]int{"revision": 8})
}

func TestDraftDryRunReturnsChangesAndConflictsWithoutWriting(t *testing.T) {
	f := makeRestoreAPIFixture(t)
	a := f.api
	path := fmt.Sprintf("/api/schedules/%d/draft/evaluate", f.currentSchedule)
	body := func(layerRevision int64, slot edit.Slot) map[string]any {
		return map[string]any{
			"scenario_id": f.scenario.ID, "revision": 0, "layer_revision": layerRevision,
			"changes": []edit.Change{{Lesson: domain.LessonID(f.firstLesson), Slot: slot}},
		}
	}
	conflict := body(7, edit.Slot{Day: "TU", Period: 2, Parity: "odd"})
	if denied := a.call(a.student, http.MethodPost, path, conflict); denied.code != http.StatusForbidden {
		t.Fatalf("student dry run = %d, want 403", denied.code)
	}
	if denied := a.call(foreignScenarioAdminToken(t, a), http.MethodPost, path, conflict); denied.code != http.StatusNotFound {
		t.Fatalf("foreign dry run = %d, want 404", denied.code)
	}
	a.expectErr(http.StatusConflict, "draft_conflict", http.MethodPost, path, body(6, edit.Slot{Day: "TU", Period: 2, Parity: "odd"}))
	var blocked, valid edit.DraftEvaluation
	a.must(http.StatusOK, http.MethodPost, path, conflict).decode(t, &blocked)
	if blocked.Valid || blocked.Evaluation.Blocking == 0 || len(blocked.After) != 1 || blocked.After[0].Period != 2 {
		t.Fatalf("hard-conflict details missing: %+v", blocked)
	}
	a.must(http.StatusOK, http.MethodPost, path, body(7, edit.Slot{Day: "MO", Period: 1, Parity: "odd"})).decode(t, &valid)
	if !valid.Valid || valid.LayerRevision != 7 || valid.BaseVersionID != f.currentVersion ||
		len(valid.Before) != 1 || valid.Before[0].Day != "TU" || len(valid.After) != 1 || valid.After[0].Day != "MO" {
		t.Fatalf("wrong dry-run before and after: %+v", valid)
	}
	var noDrafts, unmodified bool
	err := a.st.Pool().QueryRow(t.Context(), `SELECT
		NOT EXISTS (SELECT 1 FROM planning_drafts WHERE scenario_id=$1),
		EXISTS (SELECT 1 FROM assignments WHERE schedule_id=$2 AND lesson_id=$3 AND day=1 AND period=1)`,
		f.scenario.ID, f.currentSchedule, f.firstLesson).Scan(&noDrafts, &unmodified)
	if err != nil || !noDrafts || !unmodified {
		t.Fatalf("dry run wrote state: %v, %v, %v", noDrafts, unmodified, err)
	}
}
