package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// TestDatasetImportKeepsHistoricalSchedules exercises replacement through the authorized HTTP
// endpoint. Every imported row is synthetic and starts from the deterministic seed fixture.
func TestDatasetImportKeepsHistoricalSchedules(t *testing.T) {
	a := newTestAPI(t)
	first := seed.PortableFromDataset(seed.Build(), "synthetic first")
	period := "2026-fall"

	firstImport := importPortable(t, a, first, period)
	wantCounts, err := first.ToDataset()
	if err != nil {
		t.Fatalf("convert synthetic fixture: %v", err)
	}
	if firstImport.Counts != wantCounts.Counts() {
		t.Fatalf("first import counts = %+v, want %+v", firstImport.Counts, wantCounts.Counts())
	}
	if firstImport.Counts.Lessons == 0 {
		t.Fatal("first import returned no lessons")
	}
	if firstImport.DatasetVersionID == 0 {
		t.Fatal("first import returned no dataset_version_id")
	}

	ctx := t.Context()
	var lessonID, roomID int64
	var disciplineName string
	var biweekly bool
	if err := a.st.Pool().QueryRow(ctx, `
		SELECT l.id, d.name, r.id, l.biweekly
		FROM lessons l
		JOIN curriculum_items ci ON ci.id = l.curriculum_item_id
		JOIN disciplines d ON d.id = ci.discipline_id
		JOIN rooms r ON r.room_type = ci.room_type
		ORDER BY l.id, r.id LIMIT 1`).Scan(&lessonID, &disciplineName, &roomID, &biweekly); err != nil {
		t.Fatalf("select synthetic lesson and room: %v", err)
	}
	q := db.New(a.st.Pool())
	schedule, err := q.CreateSchedule(ctx, "synthetic saved schedule")
	if err != nil {
		t.Fatalf("create saved schedule: %v", err)
	}
	parity := db.ParityEvery
	if biweekly {
		parity = db.ParityOdd
	}
	if _, err := a.st.Pool().Exec(ctx, `
		INSERT INTO assignments (schedule_id, lesson_id, day, period, parity, room_id)
		VALUES ($1, $2, 0, 1, $3, $4)`, schedule.ID, lessonID, parity, roomID); err != nil {
		t.Fatalf("assign synthetic lesson: %v", err)
	}

	before := scheduleSnapshot(t, a, schedule.ID)
	var beforeVersion int64
	if err := a.st.Pool().QueryRow(ctx, `SELECT dataset_version_id FROM schedules WHERE id = $1`, schedule.ID).Scan(&beforeVersion); err != nil {
		t.Fatalf("read saved schedule version: %v", err)
	}
	if beforeVersion != firstImport.DatasetVersionID {
		t.Fatalf("schedule dataset_version_id = %d, want %d", beforeVersion, firstImport.DatasetVersionID)
	}
	var oldPeriodStart string
	if err := a.st.Pool().QueryRow(ctx, `SELECT starts_at::text FROM periods WHERE number = 1`).Scan(&oldPeriodStart); err != nil {
		t.Fatalf("read first period: %v", err)
	}

	second := first
	second.Name = "synthetic replacement"
	second.Periods = append([]seed.PortablePeriod(nil), first.Periods...)
	second.Periods[0].Start = "07:00"
	second.Disciplines = append([]seed.PortableDiscipline(nil), first.Disciplines...)
	for i := range second.Disciplines {
		second.Disciplines[i].Name += " (replacement)"
	}
	secondImport := importPortable(t, a, second, period)
	if secondImport.DatasetVersionID == 0 || secondImport.DatasetVersionID == firstImport.DatasetVersionID {
		t.Fatalf("replacement dataset_version_id = %d, first = %d", secondImport.DatasetVersionID, firstImport.DatasetVersionID)
	}

	after := scheduleSnapshot(t, a, schedule.ID)
	assertScheduleSnapshotEqual(t, before, after)
	if after["archived"] != true {
		t.Errorf("historical schedule archived = %v, want true", after["archived"])
	}
	if got := numberField(after, "dataset_version_id"); got != float64(beforeVersion) {
		t.Errorf("historical schedule dataset_version_id did not match the original version ID")
	}
	if got := nestedString(after, "lessons", 0, "discipline"); got != disciplineName {
		t.Errorf("historical lesson discipline did not match the original value")
	}
	if got := nestedNumber(after, "lessons", 0, "id"); got != float64(lessonID) {
		t.Errorf("historical lesson ID = %v, want %d", got, lessonID)
	}
	move := map[string]any{"changes": []any{map[string]any{
		"lesson_id": lessonID,
		"slot":      map[string]any{"day": "MO", "period": 2, "parity": "every"},
	}}}
	a.expectErr(http.StatusConflict, "schedule_archived", http.MethodPost,
		fmt.Sprintf("/api/schedules/%d/move", schedule.ID), move)
	var currentPeriodStart string
	if err := a.st.Pool().QueryRow(ctx, `SELECT starts_at::text FROM periods WHERE number = 1`).Scan(&currentPeriodStart); err != nil {
		t.Fatalf("read replacement period: %v", err)
	}
	if currentPeriodStart == oldPeriodStart {
		t.Errorf("replacement retained period start %q", currentPeriodStart)
	}

	newSchedule, err := q.CreateSchedule(ctx, "synthetic replacement schedule")
	if err != nil {
		t.Fatalf("create schedule under replacement dataset: %v", err)
	}
	var schedules []map[string]any
	a.must(http.StatusOK, http.MethodGet, "/api/schedules", nil).decode(t, &schedules)
	if len(schedules) != 2 {
		t.Errorf("schedule list after replacement has %d rows, want both archived and active schedules: %v", len(schedules), schedules)
	} else {
		ids := map[float64]bool{numberField(schedules[0], "id"): true, numberField(schedules[1], "id"): true}
		if !ids[float64(schedule.ID)] || !ids[float64(newSchedule.ID)] {
			t.Errorf("schedule list after replacement = %v, want IDs %d and %d", schedules, schedule.ID, newSchedule.ID)
		}
	}

	activeBefore := currentDatasetVersion(t, a)
	invalid := second
	invalid.Periods = append([]seed.PortablePeriod(nil), second.Periods...)
	invalid.Periods[0].Start = "not-a-time"
	a.expectErr(http.StatusUnprocessableEntity, "validation_failed", http.MethodPost, "/api/dataset", map[string]any{
		"confirm_replace": true, "academic_period": period, "dataset": invalid,
	})
	if got := currentDatasetVersion(t, a); got != activeBefore {
		t.Errorf("failed import changed active version from %d to %d", activeBefore, got)
	}
}

func TestDatasetImportPreservesCurriculumDepartment(t *testing.T) {
	a := newTestAPI(t)
	ctx := t.Context()
	for _, key := range []string{"synthetic-first", "synthetic-second"} {
		if _, err := a.st.UpsertDepartment(ctx, db.UpsertDepartmentParams{Key: key, Name: key}); err != nil {
			t.Fatal(err)
		}
	}

	dataset := seed.PortableFromDataset(seed.Build(), "synthetic departments")
	first, second := &dataset.CurriculumItems[0], &dataset.CurriculumItems[1]
	first.DepartmentKey = "synthetic-first"
	second.DepartmentKey = "synthetic-second"
	second.Teacher, second.TeacherIDs = first.Teacher, first.TeacherIDs
	second.TeacherMode = first.TeacherMode

	const period = "synthetic term"
	result := importPortable(t, a, dataset, period)
	problem, err := a.st.LoadProblemVersion(ctx, result.DatasetVersionID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := a.st.ListCurriculumItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if items[0].TeacherID != items[1].TeacherID {
		t.Fatal("expected the same lead instructor for both positions")
	}
	for i, want := range []string{"synthetic-first", "synthetic-second", ""} {
		if items[i].DepartmentKey.String != want {
			t.Errorf("position %d department = %q, want %q", i, items[i].DepartmentKey.String, want)
		}
	}
	seen := make(map[string]bool)
	for _, lesson := range problem.Lessons {
		seen[lesson.DepartmentKey] = true
	}
	if !seen[first.DepartmentKey] || !seen[second.DepartmentKey] {
		t.Fatal("versioned lessons lost their curriculum departments")
	}

	first.DepartmentKey = "unknown-department"
	a.expectErr(http.StatusUnprocessableEntity, "validation_failed", http.MethodPost, "/api/dataset", map[string]any{
		"confirm_replace": true, "academic_period": period, "dataset": dataset,
	})
	if got := currentDatasetVersion(t, a); got != result.DatasetVersionID {
		t.Errorf("failed import changed the active version to %d", got)
	}
}

type datasetImportResult struct {
	seed.Counts
	DatasetVersionID int64 `json:"dataset_version_id"`
}

func importPortable(t *testing.T, a *testAPI, dataset seed.PortableDataset, academicPeriod string) datasetImportResult {
	t.Helper()
	var result datasetImportResult
	a.must(http.StatusOK, http.MethodPost, "/api/dataset", map[string]any{
		"confirm_replace": true,
		"academic_period": academicPeriod,
		"dataset":         dataset,
	}).decode(t, &result)
	return result
}

func scheduleSnapshot(t *testing.T, a *testAPI, id int64) map[string]any {
	t.Helper()
	var out map[string]any
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/schedules/%d", id), nil).decode(t, &out)
	return out
}

func assertScheduleSnapshotEqual(t *testing.T, want, got map[string]any) {
	t.Helper()
	for _, key := range []string{"id", "name", "days", "periods_per_day", "periods", "lessons", "placed", "teaching_weeks"} {
		if !jsonEqual(want[key], got[key]) {
			t.Errorf("historical schedule field %q changed across replacement", key)
		}
	}
}

func currentDatasetVersion(t *testing.T, a *testAPI) int64 {
	t.Helper()
	var id int64
	if err := a.st.Pool().QueryRow(t.Context(), `SELECT dataset_version_id FROM active_dataset WHERE singleton`).Scan(&id); err != nil {
		t.Fatalf("read active dataset version: %v", err)
	}
	return id
}

func jsonEqual(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

func numberField(m map[string]any, key string) float64 {
	value, _ := m[key].(float64)
	return value
}

func nestedString(m map[string]any, key string, index int, field string) string {
	rows, _ := m[key].([]any)
	if len(rows) <= index {
		return ""
	}
	row, _ := rows[index].(map[string]any)
	value, _ := row[field].(string)
	return value
}

func nestedNumber(m map[string]any, key string, index int, field string) any {
	rows, _ := m[key].([]any)
	if len(rows) <= index {
		return nil
	}
	row, _ := rows[index].(map[string]any)
	return row[field]
}

func TestActiveSourceAndGuardedReplacement(t *testing.T) {
	a := newTestAPI(t)
	source := seed.PortableFromDataset(seed.Build(), "Synthetic source")
	first := importPortable(t, a, source, "synthetic-source-chain")
	var result struct {
		Dataset          seed.PortableDataset `json:"dataset"`
		DatasetVersionID int64                `json:"dataset_version_id"`
		Period           string               `json:"academic_period"`
	}
	a.must(200, "GET", "/api/dataset/active-source", nil).decode(t, &result)
	if result.DatasetVersionID != first.DatasetVersionID || result.Dataset.Name != source.Name || result.Period != "synthetic-source-chain" {
		t.Fatalf("unexpected active source metadata")
	}
	if r := a.call(a.student, "GET", "/api/dataset/active-source", nil); r.code != 403 {
		t.Fatalf("student access to active source = %d", r.code)
	}
	teachers, err := a.st.ListTeachers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.AddDatedTeacherBlock(t.Context(), db.AddDatedTeacherBlockParams{TeacherID: teachers[0].ID, Source: "council:synthetic", Date: "2027-01-15", Period: 1}); err != nil {
		t.Fatal(err)
	}
	result.Dataset.Name = "updated source"
	var next datasetImportResult
	a.must(200, "POST", "/api/dataset", map[string]any{"confirm_replace": true, "academic_period": result.Period, "dataset": result.Dataset, "expected_dataset_version_id": first.DatasetVersionID}).decode(t, &next)
	blocks, err := a.st.ListDatedTeacherBlocks(t.Context())
	if err != nil || len(blocks) != 1 || blocks[0].Date != "2027-01-15" {
		t.Fatalf("dated teacher constraint lost: %v", err)
	}
	teacher, err := a.st.GetTeacher(t.Context(), blocks[0].TeacherID)
	if err != nil || teacher.FullName != teachers[0].FullName {
		t.Fatal("dated constraint moved to another teacher")
	}

	r := a.must(409, "POST", "/api/dataset", map[string]any{"confirm_replace": true, "academic_period": result.Period, "dataset": source, "expected_dataset_version_id": first.DatasetVersionID})
	if r.errCode() != "dataset_changed" || currentDatasetVersion(t, a) != next.DatasetVersionID {
		t.Fatal("stale source preview overwrote newer dataset")
	}
}
