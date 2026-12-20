package api

import (
	"encoding/json"
	"fmt"
	"math/bits"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// Exercise actual generation jobs and durable scenario versions, not SQL-injected results.
func TestSyntheticPilotThreeForms(t *testing.T) {
	t.Setenv("SOLVER_PARALLELISM", "1")
	t.Setenv("TIMETABLE_SEMESTER_CONFIG", "")
	a := newTestAPI(t)
	const calendarKey = "pilot-synthetic"
	cal := calendar.GroupCalendar{
		Key: calendarKey, StartDate: "2027-02-01", EndDate: "2027-02-14",
		Weeks: []int{1, 2}, WeekStarts: map[int]string{1: "2027-02-01", 2: "2027-02-08"},
		FirstCycle: "A", Confirmed: true,
	}
	a.must(http.StatusOK, http.MethodPut, "/api/group-calendars/"+calendarKey, cal)
	data := seed.PortableDataset{
		Format: seed.PortableFormat, Version: seed.PortableVersion, Name: "Pilot synthetic dataset",
		ExactWeeks: true, SemesterWeeks: 2, TimeGrid: seed.PortableTimeGrid{Days: 6, PeriodsPerDay: 2},
		Periods:     []seed.PortablePeriod{{Number: 1, Start: "17:20", End: "18:50"}, {Number: 2, Start: "19:00", End: "20:30"}},
		Buildings:   []seed.PortableBuilding{{Key: "b", Name: "Building"}},
		Rooms:       []seed.PortableRoom{{Key: "r", Building: "b", Name: "Room", Type: "lecture", Capacity: 40, SourceStatus: "available"}},
		RoomTypes:   []seed.PortableRoomType{{Code: "lecture", Name: "Lecture"}},
		Teachers:    []seed.PortableTeacher{{Key: "t", FullName: "Synthetic Teacher"}, {Key: "t2", FullName: "Synthetic Co-teacher"}},
		Disciplines: []seed.PortableDiscipline{{Key: "d", Name: "Synthetic subject"}},
	}
	for i, form := range []string{"full_time", "part_time", "correspondence"} {
		key := fmt.Sprintf("g%d", i+1)
		group := seed.PortableGroup{Key: key, Size: 10, StudyForm: form, EducationLevel: "bachelor", Course: 1, CalendarKey: calendarKey}
		if form == "full_time" {
			group.VUCDay = "WE"
		}
		data.Groups = append(data.Groups, group)
		item := seed.PortableCurriculumItem{
			Discipline: "d", Kind: db.LessonKindLecture, Teacher: "t", RoomType: "lecture", SemesterHours: 2,
			Audience: []seed.PortableAudience{{Group: key}},
		}
		if form == "part_time" {
			data.Subgroups = append(data.Subgroups, seed.PortableSubgroup{Group: key, Division: "synthetic", Part: 1, Size: 5})
			item.Audience[0].Division, item.Audience[0].Part = "synthetic", 1
		}
		if form == "correspondence" {
			item.TeacherIDs = []string{"t", "t2"}
		}
		data.CurriculumItems = append(data.CurriculumItems, item)
	}
	// The external teacher may only teach on Tuesday and Wednesday. Both
	// periods are available on those days; all other periods are blocked.
	for _, day := range []int{0, 3, 4, 5} {
		for _, period := range []int{1, 2} {
			data.ExternalTeacherBlocks = append(data.ExternalTeacherBlocks, seed.PortableExternalTeacherBlock{
				Teacher: "t", Day: day, Period: period,
			})
		}
	}
	data.RoomAvail = []seed.PortableRoomAvailability{
		{Room: "r", Day: 1, Period: 2, Parity: db.ParityEvery, Status: db.AvailabilityUnavailable},
	}
	dataset := importPortable(t, a, data, calendarKey)
	profile := createScenarioTestWeightProfile(t, a, "pilot synthetic weights", 1)
	sc := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-pilot-workflow", "Synthetic pilot", dataset.DatasetVersionID, profile, 515))
	base := fmt.Sprintf("/api/scenarios/%d", sc.ID)
	if got := a.call(a.student, http.MethodGet, base+"/history", nil); got.code != http.StatusForbidden {
		t.Fatalf("student history status=%d, want forbidden", got.code)
	}
	if got := a.call("", http.MethodGet, base+"/history", nil); got.code != http.StatusUnauthorized {
		t.Fatalf("anonymous history status=%d, want unauthorized", got.code)
	}
	foreign := foreignScenarioAdminToken(t, a)
	if got := a.call(foreign, http.MethodGet, base+"/history", nil); got.code != http.StatusNotFound {
		t.Fatalf("unrelated admin history status=%d, want not found", got.code)
	}
	// A second router shares only the database and signing secret, not a local
	// generation manager. It stands in for another HTTP replica serving tab B.
	other := *a
	other.h = NewRouter(Deps{Store: a.st, Auth: auth.NewService(a.st, auth.Config{Secret: []byte("kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk")}, nil)})

	type pilotLayerState struct {
		CurrentLayer string `json:"current_layer"`
		Revision     int64  `json:"revision"`
	}
	var state pilotLayerState
	a.must(http.StatusOK, http.MethodGet, base+"/layers", nil).decode(t, &state)

	layers := []engine.StudyFormLayer{engine.LayerFullTime, engine.LayerFullTimeAndPartTime, engine.LayerAllForms}
	schedules := make([]int64, 0, len(layers))
	var snapshot pinnedPreview
	for index, layer := range layers {
		var job jobView
		request := map[string]any{"scenario_id": sc.ID, "layer": layer, "time_mode": "duration", "duration_seconds": 1, "seed": 515}
		if index == 0 {
			request["time_mode"] = "until_stopped"
			delete(request, "duration_seconds")
		}
		a.must(http.StatusAccepted, http.MethodPost, "/api/schedule-jobs", request).decode(t, &job)
		jobPath := "/api/schedule-jobs/" + job.ID
		if index == 0 {
			t.Cleanup(func(path string, handler http.Handler) func() {
				return func() {
					stopping := *a
					stopping.h = handler
					stopping.do(http.MethodPost, path+"/stop", nil)
				}
			}(jobPath, a.h))
			pollPilotJob(t, &other, jobPath, func(v jobView) bool { return v.Preview != nil })
			if got := other.call(other.student, http.MethodPost, jobPath+"/stop", nil); got.code != http.StatusForbidden {
				t.Fatalf("student stop status=%d, want forbidden", got.code)
			}
			for _, attempt := range []struct{ method, suffix string }{
				{http.MethodGet, ""}, {http.MethodPost, "/stop"}, {http.MethodPost, "/continue"},
			} {
				if got := other.call(foreign, attempt.method, jobPath+attempt.suffix, nil); got.code != http.StatusNotFound {
					t.Fatalf("unrelated admin %s %s: %d, want not found", attempt.method, attempt.suffix, got.code)
				}
			}
			jobList := other.call(foreign, http.MethodGet, "/api/schedule-jobs", nil)
			if jobList.code != http.StatusOK {
				t.Fatalf("unrelated admin list returned %d", jobList.code)
			}
			var foreignJobs []jobView
			jobList.decode(t, &foreignJobs)
			if len(foreignJobs) != 0 {
				t.Fatal("an unrelated admin could list another scenario's jobs")
			}
			other.must(http.StatusOK, http.MethodPost, jobPath+"/stop", nil)
			stopped := pollPilotJob(t, a, jobPath, func(v jobView) bool { return v.Status == "cancelled" })
			if stopped.ScheduleID == 0 {
				t.Fatal("stop lost the best schedule")
			}
			other.must(http.StatusOK, http.MethodPost, jobPath+"/previews", map[string]any{
				"best_revision": stopped.BestRevision,
			}).decode(t, &snapshot)
			if snapshot.VersionID <= 0 || snapshot.JobID != job.ID {
				t.Fatalf("snapshot was not saved for the stopped job: %+v", snapshot)
			}
			var continuation jobView
			other.must(http.StatusAccepted, http.MethodPost, jobPath+"/continue", map[string]any{
				"time_mode": "duration", "duration_seconds": 1,
			}).decode(t, &continuation)
			if continuation.ContinuationOf != job.ID {
				t.Fatalf("continuation lost its parent: %+v", continuation)
			}
			jobPath = "/api/schedule-jobs/" + continuation.ID
		}
		saved := pollPilotJob(t, a, jobPath, func(v jobView) bool { return v.Status == "completed" })
		if saved.ScheduleID <= 0 || saved.Result == nil || saved.Result.Placed != index+1 || saved.Result.MissingHours != 0 || saved.Result.HardViolations != 0 {
			t.Fatalf("layer %s job did not save its complete subset: %+v", layer, saved.Result)
		}
		schedules = append(schedules, saved.ScheduleID)
		revision := state.Revision
		var replies [2]response
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, tab := range []*testAPI{a, &other} {
			wg.Go(func() {
				<-start
				replies[i] = tab.do(http.MethodPost, base+"/layers/advance", map[string]any{"revision": revision})
			})
		}
		close(start)
		wg.Wait()
		var committed [2]pilotLayerState
		for i, reply := range replies {
			if reply.code != http.StatusOK {
				t.Fatalf("advance from tab %d: status %d: %s", i+1, reply.code, reply.body)
			}
			reply.decode(t, &committed[i])
		}
		if committed[0] != committed[1] || committed[0].Revision != revision+1 {
			t.Fatalf("two tabs disagreed or advanced more than one revision: %+v", committed)
		}
		state = committed[0]
	}

	if state.CurrentLayer != "complete" {
		t.Fatalf("final layer=%s, want complete", state.CurrentLayer)
	}
	// Build a fresh router against the same DB to verify that reopening
	// versions doesn't depend on a running process's in-memory job manager.
	a.h = NewRouter(Deps{Store: a.st, Auth: auth.NewService(a.st, auth.Config{Secret: []byte("kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk")}, nil)})
	var reopened pinnedPreview
	a.must(http.StatusOK, http.MethodGet,
		fmt.Sprintf("/api/schedule-jobs/%s/previews/%s", snapshot.JobID, snapshot.BestRevision), nil).decode(t, &reopened)
	var preview generation.Preview
	if err := json.Unmarshal(reopened.Preview, &preview); err != nil {
		t.Fatal(err)
	}
	if reopened.VersionID != snapshot.VersionID || previewRevision(&preview) != snapshot.BestRevision {
		t.Fatal("saved preview did not reopen as its immutable revision")
	}
	var history []struct {
		ID         int64                 `json:"id"`
		Kind       string                `json:"kind"`
		ParentID   *int64                `json:"parent_id"`
		ScheduleID *int64                `json:"schedule_id"`
		Layer      engine.StudyFormLayer `json:"layer"`
		Complete   bool                  `json:"complete"`
	}
	a.must(http.StatusOK, http.MethodGet, base+"/history", nil).decode(t, &history)
	var versionIDs []int64
	for _, v := range history {
		if v.Kind != "layer" {
			continue
		}
		index := len(versionIDs)
		if index >= len(schedules) || v.ScheduleID == nil || *v.ScheduleID != schedules[index] || v.Layer != layers[index] {
			t.Fatalf("unexpected saved layer in history: %+v", v)
		}
		if index > 0 && (v.ParentID == nil || *v.ParentID != versionIDs[index-1]) {
			t.Fatalf("layer %s lost parent", v.Layer)
		}
		versionIDs = append(versionIDs, v.ID)
	}
	if len(versionIDs) != len(layers) {
		t.Fatalf("restored %d layers, want %d", len(versionIDs), len(layers))
	}

	var detail scheduleDetail
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/schedules/%d", schedules[2]), nil).decode(t, &detail)
	if !slices.Equal(detail.IncludedForms, []string{"full_time", "part_time", "correspondence"}) || detail.Placed != 3 {
		t.Fatalf("restored schedule forms=%v placements=%d", detail.IncludedForms, detail.Placed)
	}
	var schedule *engine.Schedule
	for i, id := range schedules {
		_, persisted, _, err := a.st.ReadSchedule(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		forms, err := layers[i].Forms()
		if err != nil {
			t.Fatal(err)
		}
		for li, a := range persisted.Assignments() {
			for _, ui := range persisted.P.Lessons[li].Units {
				form := persisted.P.Groups[persisted.P.Units[ui].Group].StudyForm
				if a.Placed && !slices.Contains(forms, form) {
					t.Fatalf("layer %s contains a placement for future form %s", layers[i], form)
				}
			}
		}
		projected, err := engine.FilterScheduleStudyForms(persisted, forms...)
		if err != nil {
			t.Fatal(err)
		}
		assertPilotCoverage(t, projected, forms)
		schedule = persisted
	}
	vucLesson := int32(-1)
	for index, placement := range schedule.Assignments() {
		if !placement.Placed || bits.OnesCount64(placement.Weeks)*int(placement.Duration) != 1 {
			t.Fatalf("fixture requires exactly two academic hours per item: %+v", placement)
		}
		if placement.Slot.Day != domain.Tuesday && placement.Slot.Day != domain.Wednesday {
			t.Fatalf("placement used a blocked external teacher day: %+v", placement)
		}
		if placement.Slot.Day == domain.Tuesday && placement.Slot.Period == 2 {
			t.Fatalf("placement used a blocked room period: %+v", placement)
		}
		lesson := schedule.P.Lessons[index]
		if len(lesson.Units) == 1 && schedule.P.Groups[schedule.P.Units[lesson.Units[0]].Group].VUCDay == "WE" {
			vucLesson = int32(index)
			if placement.Slot.Day == domain.Wednesday {
				t.Fatalf("placement used the group's individual VUC day: %+v", placement)
			}
		}
	}
	if vucLesson < 0 {
		t.Fatal("individual VUC day disappeared from the stored schedule")
	}

	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("%s/comparison?left_version_id=%d&right_version_id=%d", base, versionIDs[0], versionIDs[2]), nil)
	draftPath := fmt.Sprintf("/api/schedules/%d/draft", schedules[2])
	// Wednesday is permitted for the teacher but blocked by the first
	// group's individual VUC day. Friday is blocked by the teacher's source.
	for _, day := range []domain.Day{domain.Wednesday, domain.Friday} {
		got := a.do(http.MethodPost, draftPath+"/move", draftMoveInput{Revision: 0, Changes: []edit.Change{{
			Lesson: schedule.P.Lessons[vucLesson].ID, Slot: edit.Slot{Day: day.String(), Period: 1},
		}}})
		if got.code != http.StatusConflict {
			t.Fatalf("manual move into blocked day %s status=%d: %s", day, got.code, got.body)
		}
	}
	pinned := true
	var moved struct {
		Draft edit.Draft `json:"draft"`
	}
	change := edit.Change{Lesson: schedule.P.Lessons[vucLesson].ID, Slot: edit.SlotOf(schedule.Assignment(vucLesson).Slot), Pinned: &pinned}
	a.must(http.StatusOK, http.MethodPost, draftPath+"/move", draftMoveInput{Revision: 0, Changes: []edit.Change{change}}).decode(t, &moved)
	var commit struct {
		VersionID  int64 `json:"version_id"`
		ScheduleID int64 `json:"schedule_id"`
	}
	a.must(http.StatusCreated, http.MethodPost, draftPath+"/commit", draftRevisionInput{Revision: moved.Draft.Revision}).decode(t, &commit)
	if commit.VersionID <= 0 || commit.ScheduleID <= 0 || commit.ScheduleID == schedules[2] {
		t.Fatalf("manual change did not create an independent version: %+v", commit)
	}
	_, edited, _, err := a.st.ReadSchedule(t.Context(), commit.ScheduleID)
	if err != nil {
		t.Fatal(err)
	}
	editedIndex, exists := edited.P.LessonIndex(change.Lesson)
	if !exists || !edited.Assignment(editedIndex).Pinned || len(hard.Check(edited, nil)) != 0 {
		t.Fatal("manual version lost its pin or gained a hard violation")
	}

	// The root has no schedule and must never be treated as an approved result.
	a.expectErr(http.StatusConflict, "version_incomplete", http.MethodPost, fmt.Sprintf("%s/versions/%d/approve", base, sc.RootVersionID), nil)
	var finalComplete bool
	for _, v := range history {
		if v.ID == versionIDs[2] {
			finalComplete = v.Complete
		}
	}
	if !finalComplete {
		t.Fatal("fully placed, confirmed synthetic semester was not ready for approval")
	}
	a.must(http.StatusOK, http.MethodPost, fmt.Sprintf("%s/versions/%d/approve", base, versionIDs[2]), nil)
	a.must(http.StatusCreated, http.MethodPost, base+"/branches", map[string]any{
		"request_id": "pilot-synthetic-fork", "name": "Synthetic pilot fork", "version_id": versionIDs[1],
	})

	// Prove that a real solver residual remains readable but cannot be
	// approved, using a distinct workload version with a blocked teacher.
	data.Name = "Pilot synthetic partial dataset"
	data.Teachers = append(data.Teachers, seed.PortableTeacher{Key: "blocked", FullName: "Unavailable Teacher"})
	data.Disciplines = append(data.Disciplines, seed.PortableDiscipline{Key: "blocked-d", Name: "Unavailable subject"})
	data.CurriculumItems = append(data.CurriculumItems, seed.PortableCurriculumItem{
		Discipline: "blocked-d", Kind: db.LessonKindLecture, Teacher: "blocked", RoomType: "lecture", SemesterHours: 2,
		Audience: []seed.PortableAudience{{Group: "g1"}},
	})
	for day := range 6 {
		for _, period := range []int{1, 2} {
			data.ExternalTeacherBlocks = append(data.ExternalTeacherBlocks, seed.PortableExternalTeacherBlock{
				Teacher: "blocked", Day: day, Period: period,
			})
		}
	}
	partialData := importPortable(t, a, data, calendarKey)
	partial := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-pilot-partial", "Synthetic partial pilot", partialData.DatasetVersionID, profile, 515))
	partialBase := fmt.Sprintf("/api/scenarios/%d", partial.ID)
	var partialJob jobView
	a.must(http.StatusAccepted, http.MethodPost, "/api/schedule-jobs", map[string]any{
		"scenario_id": partial.ID, "time_mode": "duration", "duration_seconds": 1, "seed": 515,
	}).decode(t, &partialJob)
	partialJob = pollPilotJob(t, a, "/api/schedule-jobs/"+partialJob.ID, func(v jobView) bool { return v.Status == "completed" })
	if partialJob.ScheduleID <= 0 || partialJob.Result == nil || partialJob.Result.Ready || partialJob.Result.MissingHours == 0 {
		t.Fatalf("solver did not produce the expected incomplete version: %+v", partialJob.Result)
	}
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/schedules/%d", partialJob.ScheduleID), nil)
	a.must(http.StatusOK, http.MethodPost, partialBase+"/layers/advance", map[string]any{"revision": 0})
	var partialHistory []struct {
		ID   int64  `json:"id"`
		Kind string `json:"kind"`
	}
	a.must(http.StatusOK, http.MethodGet, partialBase+"/history", nil).decode(t, &partialHistory)
	var incompleteID int64
	for _, v := range partialHistory {
		if v.Kind == "layer" {
			incompleteID = v.ID
		}
	}
	if incompleteID <= 0 {
		t.Fatal("incomplete layer was not saved for review")
	}
	a.expectErr(http.StatusConflict, "version_incomplete", http.MethodPost, fmt.Sprintf("%s/versions/%d/approve", partialBase, incompleteID), nil)
}

// Read the actual saved placements rather than accepting the searcher's totals.
// Each synthetic form has one item of exactly two academic hours. A missing
// form or even a compensating surplus in another form must fail.
func assertPilotCoverage(t *testing.T, schedule *engine.Schedule, forms []string) {
	t.Helper()
	if violations := hard.Check(schedule, nil); len(violations) != 0 {
		t.Fatalf("independent hard check (%v): %+v", forms, violations)
	}
	hours := make(map[string]int, len(forms))
	for i, a := range schedule.Assignments() {
		if !a.Placed {
			t.Fatalf("unplaced synthetic item %d (%v)", i, forms)
		}
		lesson := schedule.P.Lessons[i]
		if len(lesson.Units) != 1 {
			t.Fatalf("unexpected synthetic audience: %+v", lesson.Units)
		}
		unit := schedule.P.Units[lesson.Units[0]]
		form := schedule.P.Groups[unit.Group].StudyForm
		hours[form] += bits.OnesCount64(a.Weeks) * int(a.Duration) * 2
		if !slices.Contains(forms, form) || form == "part_time" && unit.Division == engine.None ||
			form == "correspondence" && len(lesson.Teachers) != 2 {
			t.Fatalf("form, subgroup or co-teacher was not preserved: %q %+v %+v", form, unit, lesson)
		}
	}
	for _, form := range forms {
		if hours[form] != 2 {
			t.Fatalf("form %q has %d academic hours, want 2", form, hours[form])
		}
	}
}

func pollPilotJob(t *testing.T, a *testAPI, path string, done func(jobView) bool) jobView {
	t.Helper()
	var job jobView
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &job)
		if job.Status == "failed" {
			t.Fatalf("%s failed: %s", path, job.Error)
		}
		if done(job) {
			return job
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s timed out after looking at status %q", path, job.Status)
	return jobView{}
}
