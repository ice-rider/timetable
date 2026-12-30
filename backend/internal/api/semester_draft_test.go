package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func TestSemesterDraftCompleteWithExternalVUCProjection(t *testing.T) {
	t.Setenv("SOLVER_PARALLELISM", "1")
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", "")
	a := newTestAPI(t)
	const key = "draft-calendar"
	start := time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)
	cal := calendar.GroupCalendar{Key: key, StartDate: start.Format(time.DateOnly),
		EndDate:    start.AddDate(0, 0, 16*7-1).Format(time.DateOnly),
		WeekStarts: map[int]string{}, FirstCycle: "A", Confirmed: true, Mode: 16}
	for week := 1; week <= 16; week++ {
		cal.Weeks = append(cal.Weeks, week)
		cal.WeekStarts[week] = start.AddDate(0, 0, (week-1)*7).Format(time.DateOnly)
	}
	a.must(http.StatusOK, http.MethodPut, "/api/group-calendars/"+key, cal)
	data := seed.PortableDataset{
		Format: seed.PortableFormat, Version: seed.PortableVersion, Name: "Synthetic VUC draft",
		ExactWeeks: true, SemesterWeeks: 16, TimeGrid: seed.PortableTimeGrid{Days: 6, PeriodsPerDay: 2},
		Periods:     []seed.PortablePeriod{{Number: 1, Start: "08:30", End: "10:00"}, {Number: 2, Start: "10:10", End: "11:40"}},
		Buildings:   []seed.PortableBuilding{{Key: "b", Name: "Building"}},
		Rooms:       []seed.PortableRoom{{Key: "r", Building: "b", Name: "Room", Type: "lecture", Capacity: 40, SourceStatus: "available"}},
		RoomTypes:   []seed.PortableRoomType{{Code: "lecture", Name: "Lecture"}},
		Teachers:    []seed.PortableTeacher{{Key: "t", FullName: "Synthetic Teacher"}},
		Disciplines: []seed.PortableDiscipline{{Key: "d", Name: "Synthetic subject"}, {Key: "vuc", Name: "Основы военной подготовки"}},
		Groups:      []seed.PortableGroup{{Key: "g", Size: 10, StudyForm: "full_time", EducationLevel: "bachelor", Course: 1, CalendarKey: key, VUCDay: "MO"}},
	}
	for _, discipline := range data.Disciplines {
		hours, reserve := 48, 1
		if discipline.Key == "vuc" {
			hours, reserve = 2, 0
		}
		data.CurriculumItems = append(data.CurriculumItems, seed.PortableCurriculumItem{
			Discipline: discipline.Key, Kind: db.LessonKindLecture, Teacher: "t", RoomType: "lecture", SemesterHours: hours, DraftReserveOccurrences: reserve,
			Audience: []seed.PortableAudience{{Group: "g"}},
		})
	}
	dataset := importPortable(t, a, data, key)
	problem, err := a.st.LoadProblemVersion(t.Context(), dataset.DatasetVersionID)
	if err != nil {
		t.Fatal(err)
	}
	var courseItem int64
	var reserveID domain.LessonID
	for _, lesson := range problem.Lessons {
		if problem.Disciplines[lesson.Discipline].Name == "Synthetic subject" {
			courseItem = lesson.Item
			if lesson.DraftReserve {
				reserveID = lesson.ID
			}
		}
	}
	if courseItem == 0 || reserveID <= 0 {
		t.Fatal("missing curriculum item or stable reserve ID in the immutable input snapshot")
	}
	calendarPath := filepath.Join(t.TempDir(), "calendar.json")
	config, err := json.Marshal(engine.SemesterConfig{Weeks: cal.Weeks, FirstCycle: "A", CalendarWeekSubsets: true, TwoWeekTemplate: true,
		CourseTerms: map[int64]engine.CourseTerm{courseItem: {TeachingWeeks: 16, Confirmed: true, DraftSurplusHours: 18}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(calendarPath, config, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", calendarPath)
	profile := createScenarioTestWeightProfile(t, a, "synthetic draft weights", 1)
	sc := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-vuc-draft", "Synthetic VUC Draft", dataset.DatasetVersionID, profile, 515))
	base := fmt.Sprintf("/api/scenarios/%d", sc.ID)
	var layer struct {
		Revision int64 `json:"revision"`
	}
	a.must(http.StatusOK, http.MethodGet, base+"/layers", nil).decode(t, &layer)

	var job jobView
	a.must(http.StatusAccepted, http.MethodPost, "/api/schedule-jobs", map[string]any{
		"scenario_id": sc.ID, "layer": engine.LayerFullTime, "time_mode": "duration", "duration_seconds": 1, "seed": 515,
	}).decode(t, &job)
	saved := pollPilotJob(t, a, "/api/schedule-jobs/"+job.ID, func(v jobView) bool { return v.Status == "completed" })
	if saved.Result == nil || !saved.Result.Ready || saved.Result.Placed != 3 || saved.Result.SurplusHours != 18 {
		t.Fatalf("expected three active occurrences and a complete generated version; got %+v", saved.Result)
	}
	a.must(http.StatusOK, http.MethodPost, base+"/layers/advance", map[string]any{"revision": layer.Revision})

	path := fmt.Sprintf("/api/schedules/%d", saved.ScheduleID)
	var schedule scheduleDetail
	a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &schedule)
	if len(schedule.Lessons) != 3 {
		t.Fatalf("external VUC projection leaked into timetable or reserve was lost: %+v", schedule.Lessons)
	}
	first, second, third := schedule.Lessons[0], schedule.Lessons[1], schedule.Lessons[2]
	if weeks := []int{len(first.Weeks), len(second.Weeks), len(third.Weeks)}; domain.LessonID(third.ID) != reserveID || !slices.Equal(weeks, []int{16, 16, 1}) {
		t.Fatalf("reopened schedule did not load the reserved occurrence + base weeks: %v", weeks)
	}
	l := first
	var day string
	for _, candidate := range []string{"TU", "WE", "TH", "FR"} {
		if candidate != first.Day && candidate != second.Day && candidate != third.Day {
			day = candidate
			break
		}
	}
	var moved struct {
		Draft edit.Draft `json:"draft"`
	}
	a.must(http.StatusOK, http.MethodPost, path+"/draft/move", map[string]any{
		"revision": 0,
		"changes":  []edit.Change{{Lesson: domain.LessonID(l.ID), Slot: edit.Slot{Day: day, Period: 1}}},
	}).decode(t, &moved)
	var commit struct {
		VersionID int64 `json:"version_id"`
	}
	a.must(http.StatusCreated, http.MethodPost, path+"/draft/commit", map[string]any{"revision": moved.Draft.Revision}).decode(t, &commit)
	approvePath := fmt.Sprintf("%s/versions/%d/approve", base, commit.VersionID)
	a.expectErr(http.StatusConflict, "surplus_confirmation_required", http.MethodPost, approvePath, nil)
	a.expectErr(http.StatusConflict, "surplus_confirmation_required", http.MethodPost, approvePath, map[string]int{"confirm_surplus_hours": 16})
	a.must(http.StatusOK, http.MethodPost, approvePath, map[string]int{"confirm_surplus_hours": 18})
	a.must(http.StatusOK, http.MethodPost, approvePath, nil)

}
