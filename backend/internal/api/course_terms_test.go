package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func TestDatasetCourseEditorPinsSettingForNewScenariosAndForks(t *testing.T) {
	t.Setenv("SOLVER_PARALLELISM", "1")
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", "")
	a := newTestAPI(t)
	const key = "synthetic-terms"
	a.must(http.StatusOK, http.MethodPut, "/api/group-calendars/"+key, calendar.GroupCalendar{
		Key: key, StartDate: "2027-02-01", EndDate: "2027-02-14",
		Weeks: []int{1, 2}, WeekStarts: map[int]string{1: "2027-02-01", 2: "2027-02-08"},
		FirstCycle: "A", Confirmed: true,
	})
	data := seed.PortableDataset{
		Format: seed.PortableFormat, Version: seed.PortableVersion, Name: "Synthetic term editor",
		ExactWeeks: true, SemesterWeeks: 2, TimeGrid: seed.PortableTimeGrid{Days: 6, PeriodsPerDay: 1},
		Periods:         []seed.PortablePeriod{{Number: 1, Start: "08:30", End: "10:00"}},
		Buildings:       []seed.PortableBuilding{{Key: "b", Name: "Building"}},
		Rooms:           []seed.PortableRoom{{Key: "r", Building: "b", Name: "Room", Type: "lecture", Capacity: 40, SourceStatus: "available"}},
		RoomTypes:       []seed.PortableRoomType{{Code: "lecture", Name: "Lecture"}},
		Teachers:        []seed.PortableTeacher{{Key: "t", FullName: "Synthetic Teacher"}},
		Disciplines:     []seed.PortableDiscipline{{Key: "d", Name: "Synthetic subject"}},
		Groups:          []seed.PortableGroup{{Key: "g", Size: 10, StudyForm: "full_time", EducationLevel: "bachelor", Course: 1, CalendarKey: key}},
		CurriculumItems: []seed.PortableCurriculumItem{{Discipline: "d", Kind: db.LessonKindLecture, Teacher: "t", RoomType: "lecture", SemesterHours: 2, Audience: []seed.PortableAudience{{Group: "g"}}}},
	}
	dataset := importPortable(t, a, data, key)
	endpoint := fmt.Sprintf("/api/dataset-versions/%d/course-terms", dataset.DatasetVersionID)
	var draft datasetCourseTermView
	a.must(http.StatusOK, http.MethodGet, endpoint, nil).decode(t, &draft)
	if draft.DatasetVersionID != dataset.DatasetVersionID || draft.Revision != 0 ||
		len(draft.Items) != 1 || !draft.Items[0].Editable || draft.Items[0].CourseTerm != nil {
		t.Fatalf("unexpected empty draft: %+v", draft)
	}
	editTerm := fmt.Sprintf("%s/%d", endpoint, draft.Items[0].ItemID)
	body := func(rev int64, week int) map[string]any {
		return map[string]any{"revision": rev, "course_term": engine.CourseTerm{
			StartWeek: week, TeachingWeeks: 1, Confirmed: true,
		}}
	}
	if response := a.call(a.student, http.MethodPut, editTerm, body(0, 1)); response.code != http.StatusForbidden {
		t.Fatalf("student editing status=%d", response.code)
	}
	a.expectErr(http.StatusUnprocessableEntity, "validation_failed", http.MethodPut, editTerm, body(0, 3))
	a.must(http.StatusOK, http.MethodPut, editTerm, body(0, 2)).decode(t, &draft)
	if draft.Revision != 1 || draft.Items[0].CourseTerm == nil || draft.Items[0].CourseTerm.StartWeek != 2 {
		t.Fatalf("first update not visible: %+v", draft)
	}
	profile := createScenarioTestWeightProfile(t, a, "synthetic course terms", 1)
	firstBody := scenarioRequest("course-terms-v1", "First course term revision", dataset.DatasetVersionID, profile, 41)
	first := postScenario(t, a, http.StatusCreated, firstBody)
	a.expectErr(http.StatusConflict, "course_terms_stale", http.MethodPut, editTerm, body(0, 1))
	a.must(http.StatusOK, http.MethodPut, editTerm, body(1, 1)).decode(t, &draft)
	second := postScenario(t, a, http.StatusCreated, scenarioRequest("course-terms-v2", "Second course term revision", dataset.DatasetVersionID, profile, 41))
	replayed := postScenario(t, a, http.StatusOK, firstBody)
	if replayed.ID != first.ID {
		t.Fatal("retry created a new scenario")
	}
	var branch scenarioDTO
	a.must(http.StatusCreated, http.MethodPost, fmt.Sprintf("/api/scenarios/%d/branches", first.ID),
		map[string]any{"request_id": "course-terms-branch", "name": "Inherits first term", "version_id": first.RootVersionID}).decode(t, &branch)
	a.must(http.StatusOK, http.MethodPut, editTerm, map[string]any{"revision": 2, "course_term": nil}).decode(t, &draft)
	if draft.Revision != 3 || draft.Items[0].CourseTerm != nil {
		t.Fatalf("clear did not remove the future scenario override: %+v", draft)
	}
	// Compute actual runs from the pinned input, not just rows copied by SQL.
	for _, trial := range []struct {
		id   int64
		week int
	}{{first.ID, 2}, {second.ID, 1}, {branch.ID, 2}} {
		var job jobView
		a.must(http.StatusAccepted, http.MethodPost, "/api/schedule-jobs", map[string]any{
			"scenario_id": trial.id, "layer": engine.LayerFullTime, "time_mode": "duration", "duration_seconds": 1,
		}).decode(t, &job)
		job = pollPilotJob(t, a, "/api/schedule-jobs/"+job.ID, func(v jobView) bool { return v.Status == "completed" })
		var actual scheduleDetail
		a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/schedules/%d", job.ScheduleID), nil).decode(t, &actual)
		if len(actual.CourseTerms) != 1 || actual.CourseTerms[0].StartWeek != trial.week ||
			len(actual.Lessons) != 1 || !slices.Equal(actual.Lessons[0].Weeks, []int{trial.week}) {
			t.Fatalf("scenario %d did not use pinned week %d: %+v", trial.id, trial.week, actual.CourseTerms)
		}
	}
	importPortable(t, a, data, key+"-replacement")
	a.expectErr(http.StatusConflict, "dataset_changed", http.MethodGet, endpoint, nil)
}
