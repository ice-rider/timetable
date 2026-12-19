package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

type scenarioDTO struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	DatasetVersionID int64  `json:"dataset_version_id"`
	AcademicPeriod   string `json:"academic_period"`
	WeightProfileID  int64  `json:"weight_profile_id"`
	Seed             int64  `json:"seed"`
	RootVersionID    int64  `json:"root_version_id"`
}

type scenarioVersionDTO struct {
	ID         int64  `json:"id"`
	ScenarioID int64  `json:"scenario_id"`
	Kind       string `json:"kind"`
	ParentID   *int64 `json:"parent_id,omitempty"`
	VUCDay     string `json:"vuc_day,omitempty"`
}

// TestScenarioCreationIdempotencyAndOwnership covers the scenario HTTP contract using only
// generated seed data and users created in the isolated storetest database.
func TestScenarioCreationIdempotencyAndOwnership(t *testing.T) {
	a := newTestAPI(t)
	firstDataset := seed.PortableFromDataset(seed.Build(), "synthetic scenario dataset one")
	firstImport := importPortable(t, a, firstDataset, "synthetic-period-one")

	secondDataset := firstDataset
	secondDataset.Name = "synthetic scenario dataset two"
	secondDataset.Periods = append([]seed.PortablePeriod(nil), firstDataset.Periods...)
	secondDataset.Periods[0].Start = "07:00"
	secondImport := importPortable(t, a, secondDataset, "synthetic-period-two")
	if firstImport.DatasetVersionID == secondImport.DatasetVersionID {
		t.Fatal("synthetic imports returned the same dataset version ID")
	}

	firstWeightID := createScenarioTestWeightProfile(t, a, "synthetic scenario weights one", 1)
	secondWeightID := createScenarioTestWeightProfile(t, a, "synthetic scenario weights two", 2)

	requestID := "scenario-idempotency-synthetic-1"
	firstRequest := scenarioRequest(requestID, "synthetic scenario one", firstImport.DatasetVersionID, firstWeightID, 101)
	first := postScenario(t, a, http.StatusCreated, firstRequest)
	assertScenarioDTO(t, first, scenarioDTO{
		ID: first.ID, Name: "synthetic scenario one", DatasetVersionID: firstImport.DatasetVersionID,
		AcademicPeriod: "synthetic-period-one", WeightProfileID: firstWeightID, Seed: 101,
	})
	if first.ID <= 0 || first.RootVersionID <= 0 {
		t.Fatalf("first scenario returned invalid IDs")
	}

	idempotent := postScenario(t, a, http.StatusOK, firstRequest)
	if idempotent != first {
		t.Fatalf("idempotent retry returned a different scenario DTO")
	}
	firstVersions := getScenarioVersions(t, a, first.ID)
	assertSingleScenarioRoot(t, firstVersions, first.ID, first.RootVersionID)

	changed := scenarioRequest(requestID, "synthetic scenario one changed", firstImport.DatasetVersionID, firstWeightID, 101)
	if conflict := a.do(http.MethodPost, "/api/scenarios", changed); conflict.code != http.StatusConflict {
		t.Errorf("changed payload retry status = %d, want %d", conflict.code, http.StatusConflict)
	}
	if got := getScenario(t, a, first.ID); got != first {
		t.Fatalf("conflicting retry changed the original scenario")
	}
	if got := getScenarioVersions(t, a, first.ID); len(got) != 1 || got[0].ID != first.RootVersionID {
		t.Fatalf("conflicting retry changed the root version history")
	}

	secondRequest := scenarioRequest("scenario-idempotency-synthetic-2", "synthetic scenario two", firstImport.DatasetVersionID, secondWeightID, 202)
	second := postScenario(t, a, http.StatusCreated, secondRequest)
	assertScenarioDTO(t, second, scenarioDTO{
		ID: second.ID, Name: "synthetic scenario two", DatasetVersionID: firstImport.DatasetVersionID,
		AcademicPeriod: "synthetic-period-one", WeightProfileID: secondWeightID, Seed: 202,
	})
	if second.ID == first.ID || second.RootVersionID == first.RootVersionID {
		t.Fatalf("independent scenarios reused IDs")
	}
	if got := getScenario(t, a, first.ID); got != first {
		t.Fatalf("creating the second scenario changed the first scenario")
	}
	assertSingleScenarioRoot(t, getScenarioVersions(t, a, second.ID), second.ID, second.RootVersionID)

	negativeSeed := scenarioRequest("scenario-negative-seed-synthetic", "synthetic negative seed", firstImport.DatasetVersionID, firstWeightID, -1)
	if invalid := a.do(http.MethodPost, "/api/scenarios", negativeSeed); invalid.code != http.StatusUnprocessableEntity {
		t.Errorf("negative seed status = %d, want %d", invalid.code, http.StatusUnprocessableEntity)
	}

	student := a.call(a.student, http.MethodPost, "/api/scenarios", scenarioRequest(
		"scenario-student-synthetic", "student synthetic scenario", firstImport.DatasetVersionID, firstWeightID, 303))
	if student.code != http.StatusForbidden {
		t.Errorf("student scenario creation status = %d, want %d", student.code, http.StatusForbidden)
	}

	foreignAdmin := foreignScenarioAdminToken(t, a)
	for _, path := range []string{
		fmt.Sprintf("/api/scenarios/%d", first.ID),
		fmt.Sprintf("/api/scenarios/%d/versions", first.ID),
	} {
		response := a.call(foreignAdmin, http.MethodGet, path, nil)
		if response.code != http.StatusNotFound {
			t.Errorf("foreign admin GET %s status = %d, want %d", path, response.code, http.StatusNotFound)
		}
	}
}

func TestVUCDayChoiceVersionsBranchFromScenarioRoot(t *testing.T) {
	a := newTestAPI(t)
	dataset := importPortable(t, a, seed.PortableFromDataset(seed.Build(), "synthetic VUC version dataset"), "synthetic-vuc-period")
	weightID := createScenarioTestWeightProfile(t, a, "synthetic VUC weights", 1)
	scenario := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-vuc-choice", "synthetic VUC scenario", dataset.DatasetVersionID, weightID, 404))
	path := fmt.Sprintf("/api/scenarios/%d/vuc-day-versions", scenario.ID)
	for _, day := range []string{"MO", "TH"} {
		response := a.do(http.MethodPost, path, map[string]any{"parent_version_id": scenario.RootVersionID, "day": day})
		if response.code != http.StatusCreated {
			t.Fatalf("select VUC day %s status = %d, want %d", day, response.code, http.StatusCreated)
		}
	}
	versions := getScenarioVersions(t, a, scenario.ID)
	if len(versions) != 3 || versions[0].Kind != "root" {
		t.Fatalf("scenario versions = %+v, want root and two VUC choices", versions)
	}
	for i, day := range []string{"MO", "TH"} {
		v := versions[i+1]
		if v.Kind != "manual" || v.VUCDay != day || v.ParentID == nil || *v.ParentID != scenario.RootVersionID {
			t.Errorf("choice %s did not branch from root: %+v", day, v)
		}
	}
	response := a.do(http.MethodPost, path, map[string]any{"parent_version_id": versions[1].ID, "day": "MO"})
	if response.code != http.StatusNotFound {
		t.Errorf("branch from non-root version status = %d, want %d", response.code, http.StatusNotFound)
	}
	if invalid := a.do(http.MethodPost, path, map[string]any{"parent_version_id": scenario.RootVersionID, "day": "FR"}); invalid.code != http.StatusUnprocessableEntity {
		t.Errorf("invalid VUC day status = %d, want %d", invalid.code, http.StatusUnprocessableEntity)
	}
}

func TestScenarioLayerAdvanceIsIdempotentAndPreservesLineage(t *testing.T) {
	a := newTestAPI(t)
	dataset := importPortable(t, a, seed.PortableFromDataset(seed.Build(), "synthetic layer dataset"), "synthetic-layer-period")
	weightID := createScenarioTestWeightProfile(t, a, "synthetic layer weights", 1)
	scenario := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-layer-scenario", "Synthetic layers", dataset.DatasetVersionID, weightID, 515))
	vucPath := fmt.Sprintf("/api/scenarios/%d/vuc-day-versions", scenario.ID)
	var vucVersion scenarioVersionDTO
	a.must(http.StatusCreated, http.MethodPost, vucPath, map[string]any{"parent_version_id": scenario.RootVersionID, "day": "MO"}).decode(t, &vucVersion)
	schedule, err := a.st.Queries.CreateSchedule(t.Context(), "synthetic incomplete layer result")
	if err != nil {
		t.Fatal(err)
	}
	result := []byte(`{"ready":false,"remaining_lesson_ids":[901],"warnings":["synthetic residual"],"hard_violations":0}`)
	if _, err := a.st.Pool().Exec(t.Context(), `INSERT INTO schedule_jobs(id,name,status,budget_seconds,seed,scenario_id,layer,schedule_id,result)
		VALUES('synthetic-layer-result','synthetic layer result','completed',1,515,$1,'full_time',$2,$3)`, scenario.ID, schedule.ID, result); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Pool().Exec(t.Context(), `UPDATE planning_layer_state SET parent_schedule_id=$2 WHERE scenario_id=$1`, scenario.ID, schedule.ID); err != nil {
		t.Fatal(err)
	}

	path := fmt.Sprintf("/api/scenarios/%d/layers/advance", scenario.ID)
	if _, err := a.st.Pool().Exec(t.Context(), `CREATE FUNCTION fail_synthetic_layer_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'synthetic layer insert failure'; END $$;
		CREATE TRIGGER fail_synthetic_layer_insert BEFORE INSERT ON planning_versions
		FOR EACH ROW WHEN (NEW.scenario_id = `+fmt.Sprint(scenario.ID)+` AND NEW.kind = 'layer')
		EXECUTE FUNCTION fail_synthetic_layer_insert()`); err != nil {
		t.Fatal(err)
	}
	failedAdvance := a.do(http.MethodPost, path, map[string]any{"revision": 1})
	if failedAdvance.code != http.StatusInternalServerError {
		t.Fatalf("injected advance failure status=%d body=%s, want 500", failedAdvance.code, failedAdvance.body)
	}
	if _, err := a.st.Pool().Exec(t.Context(), `DROP TRIGGER fail_synthetic_layer_insert ON planning_versions; DROP FUNCTION fail_synthetic_layer_insert()`); err != nil {
		t.Fatal(err)
	}
	assertLayerVersionCount(t, a, scenario.ID, 0)
	var unchangedLayer string
	var unchangedRevision int64
	if err := a.st.Pool().QueryRow(t.Context(), `SELECT current_layer,revision FROM planning_layer_state WHERE scenario_id=$1`, scenario.ID).Scan(&unchangedLayer, &unchangedRevision); err != nil {
		t.Fatal(err)
	}
	if unchangedLayer != "full_time" || unchangedRevision != 1 {
		t.Fatalf("failed advance changed layer state to %s revision %d", unchangedLayer, unchangedRevision)
	}
	responses := make(chan response, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses <- a.do(http.MethodPost, path, map[string]any{"revision": 1})
		}()
	}
	wg.Wait()
	close(responses)
	for response := range responses {
		if response.code != http.StatusOK {
			t.Fatalf("concurrent duplicate advance status=%d body=%s", response.code, response.body)
		}
		var state struct {
			CurrentLayer string `json:"current_layer"`
			Revision     int64  `json:"revision"`
		}
		response.decode(t, &state)
		if state.CurrentLayer != "full_time_part_time" || state.Revision != 2 {
			t.Fatalf("first advance state=%+v", state)
		}
	}
	assertLayerVersionCount(t, a, scenario.ID, 1)
	var firstLayerID int64
	if err := a.st.Pool().QueryRow(t.Context(), `SELECT id FROM planning_versions WHERE scenario_id=$1 AND kind='layer' AND layer='full_time'`, scenario.ID).Scan(&firstLayerID); err != nil {
		t.Fatal(err)
	}
	if denied := a.do(http.MethodPost, fmt.Sprintf("/api/scenarios/%d/versions/%d/approve", scenario.ID, firstLayerID), nil); denied.code != http.StatusConflict || denied.errCode() != "version_incomplete" {
		t.Fatalf("approve incomplete layer status=%d code=%q, want conflict/version_incomplete", denied.code, denied.errCode())
	}

	for revision, wantLayer := range []string{"all_forms", "complete"} {
		var state struct {
			CurrentLayer string `json:"current_layer"`
			Revision     int64  `json:"revision"`
		}
		a.must(http.StatusOK, http.MethodPost, path, map[string]any{"revision": revision + 2}).decode(t, &state)
		if state.CurrentLayer != wantLayer || state.Revision != int64(revision+3) {
			t.Fatalf("advance %d state=%+v, want layer %s", revision+3, state, wantLayer)
		}
	}
	assertLayerVersionCount(t, a, scenario.ID, 3)
	rows, err := a.st.Pool().Query(t.Context(), `SELECT version.layer,version.parent_id,COALESCE(version.vuc_version_id,0),version.remaining_lesson_ids,version.warnings,version.complete
		FROM planning_versions version WHERE version.scenario_id=$1 AND version.kind='layer' ORDER BY version.id`, scenario.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	wantLayers := []string{"full_time", "full_time_part_time", "all_forms"}
	var previous int64 = vucVersion.ID
	for i, wantLayer := range wantLayers {
		if !rows.Next() {
			t.Fatalf("missing layer version %s", wantLayer)
		}
		var id, parentID int64
		var layer string
		var vucID int64
		var remainingRaw, warningsRaw []byte
		var complete bool
		if err := rows.Scan(&layer, &parentID, &vucID, &remainingRaw, &warningsRaw, &complete); err != nil {
			t.Fatal(err)
		}
		if err := a.st.Pool().QueryRow(t.Context(), `SELECT id FROM planning_versions WHERE scenario_id=$1 AND kind='layer' AND layer=$2 ORDER BY id LIMIT 1`, scenario.ID, layer).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if layer != wantLayer || parentID != previous {
			t.Fatalf("layer[%d]=%s parent=%d, want %s parent=%d", i, layer, parentID, wantLayer, previous)
		}
		if vucID != vucVersion.ID {
			t.Fatalf("layer %s VUC version=%d, want shared version %d", layer, vucID, vucVersion.ID)
		}
		var remaining []int64
		var warnings []string
		if err := json.Unmarshal(remainingRaw, &remaining); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(warningsRaw, &warnings); err != nil {
			t.Fatal(err)
		}
		if len(remaining) != 1 || remaining[0] != 901 || len(warnings) != 1 || warnings[0] != "synthetic residual" || complete {
			t.Fatalf("layer %s lost incomplete result metadata: remaining=%v warnings=%v complete=%v", layer, remaining, warnings, complete)
		}
		previous = id
	}
	if rows.Next() {
		t.Fatal("unexpected extra layer version")
	}
	var history []struct {
		Layer              string   `json:"layer"`
		RemainingLessonIDs []int64  `json:"remaining_lesson_ids"`
		Warnings           []string `json:"warnings"`
		Complete           bool     `json:"complete"`
	}
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/scenarios/%d/history", scenario.ID), nil).decode(t, &history)
	var foundWarning bool
	for _, version := range history {
		if version.Layer == "full_time" && len(version.Warnings) == 1 && version.Warnings[0] == "synthetic residual" && len(version.RemainingLessonIDs) == 1 && version.RemainingLessonIDs[0] == 901 && !version.Complete {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("history did not expose the incomplete layer warning and residual: %+v", history)
	}
}

func TestScenarioForkBranchesAndConcurrentApprovalAreIndependent(t *testing.T) {
	a := newTestAPI(t)
	dataset := importPortable(t, a, seed.PortableFromDataset(seed.Build(), "synthetic branch dataset"), "synthetic-branch-period")
	weightID := createScenarioTestWeightProfile(t, a, "synthetic branch weights", 1)
	scenario := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-branch-source", "Branch source", dataset.DatasetVersionID, weightID, 616))
	vucPath := fmt.Sprintf("/api/scenarios/%d/vuc-day-versions", scenario.ID)
	var vucVersion scenarioVersionDTO
	a.must(http.StatusCreated, http.MethodPost, vucPath, map[string]any{"parent_version_id": scenario.RootVersionID, "day": "MO"}).decode(t, &vucVersion)
	schedule, err := a.st.Queries.CreateSchedule(t.Context(), "synthetic approved layer")
	if err != nil {
		t.Fatal(err)
	}
	var layerVersionID int64
	if err := a.st.Pool().QueryRow(t.Context(), `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id,vuc_version_id,complete)
		VALUES($1,$2,'layer','full_time',$3,$2,true) RETURNING id`, scenario.ID, vucVersion.ID, schedule.ID).Scan(&layerVersionID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Pool().Exec(t.Context(), `UPDATE planning_layer_state SET current_layer='full_time',parent_schedule_id=$2,current_version_id=$3 WHERE scenario_id=$1`, scenario.ID, schedule.ID, layerVersionID); err != nil {
		t.Fatal(err)
	}

	approvePath := fmt.Sprintf("/api/scenarios/%d/versions/%d/approve", scenario.ID, layerVersionID)
	approvalResponses := make(chan response, 2)
	var approvalWG sync.WaitGroup
	for range 2 {
		approvalWG.Add(1)
		go func() {
			defer approvalWG.Done()
			approvalResponses <- a.do(http.MethodPost, approvePath, nil)
		}()
	}
	approvalWG.Wait()
	close(approvalResponses)
	for result := range approvalResponses {
		if result.code != http.StatusOK {
			t.Fatalf("concurrent approval status=%d body=%s", result.code, result.body)
		}
	}
	var approvals int
	if err := a.st.Pool().QueryRow(t.Context(), `SELECT count(*) FROM planning_approvals WHERE scenario_id=$1 AND version_id=$2`, scenario.ID, layerVersionID).Scan(&approvals); err != nil {
		t.Fatal(err)
	}
	if approvals != 1 {
		t.Fatalf("duplicate approvals=%d, want 1", approvals)
	}

	sourcePath := fmt.Sprintf("/api/scenarios/%d/branches", scenario.ID)
	createBranch := func(requestID, name string) scenarioDTO {
		t.Helper()
		var branch scenarioDTO
		a.must(http.StatusCreated, http.MethodPost, sourcePath, map[string]any{"request_id": requestID, "name": name, "version_id": layerVersionID}).decode(t, &branch)
		return branch
	}
	first := createBranch("synthetic-branch-a", "Branch A")
	second := createBranch("synthetic-branch-b", "Branch B")
	if first.ID == second.ID || first.RootVersionID == second.RootVersionID {
		t.Fatal("independent forks reused scenario or root IDs")
	}
	var replay scenarioDTO
	a.must(http.StatusOK, http.MethodPost, sourcePath, map[string]any{"request_id": "synthetic-branch-a", "name": "Branch A", "version_id": layerVersionID}).decode(t, &replay)
	if replay.ID != first.ID || replay.RootVersionID != first.RootVersionID {
		t.Fatalf("idempotent fork replay=%+v, want %+v", replay, first)
	}

	for _, branch := range []scenarioDTO{first, second} {
		var parentID, rootID, vucRootID, scheduleID int64
		var layer string
		var day string
		if err := a.st.Pool().QueryRow(t.Context(), `SELECT root.parent_id,root.vuc_day,root.id,state.current_layer,state.parent_schedule_id,state.vuc_version_id
			FROM planning_versions root JOIN planning_layer_state state ON state.scenario_id=root.scenario_id
			WHERE root.id=$1 AND root.kind='root'`, branch.RootVersionID).
			Scan(&parentID, &day, &rootID, &layer, &scheduleID, &vucRootID); err != nil {
			t.Fatal(err)
		}
		if parentID != layerVersionID || day != "MO" || rootID != branch.RootVersionID || vucRootID != branch.RootVersionID || layer != "full_time" || scheduleID != schedule.ID {
			t.Fatalf("fork %d lineage/state parent=%d day=%s root=%d vuc=%d layer=%s schedule=%d", branch.ID, parentID, day, rootID, vucRootID, layer, scheduleID)
		}
	}
	compareVersions := func(left, right int64) {
		t.Helper()
		var comparison struct {
			LeftVersionID      int64 `json:"left_version_id"`
			RightVersionID     int64 `json:"right_version_id"`
			DatasetCompatible  bool  `json:"dataset_compatible"`
			CalendarCompatible bool  `json:"calendar_compatible"`
			Changes            struct {
				Added   int `json:"added"`
				Removed int `json:"removed"`
				Changed int `json:"changed"`
			} `json:"changes"`
		}
		path := fmt.Sprintf("/api/scenarios/%d/comparison?left_version_id=%d&right_version_id=%d", first.ID, left, right)
		a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &comparison)
		if comparison.LeftVersionID != left || comparison.RightVersionID != right || !comparison.DatasetCompatible || !comparison.CalendarCompatible || comparison.Changes.Added != 0 || comparison.Changes.Removed != 0 || comparison.Changes.Changed != 0 {
			t.Fatalf("comparison %d -> %d = %+v", left, right, comparison)
		}
	}
	compareVersions(layerVersionID, first.RootVersionID)       // adjacent lineage versions
	compareVersions(first.RootVersionID, second.RootVersionID) // sibling branches

	branchAdvance := fmt.Sprintf("/api/scenarios/%d/layers/advance", first.ID)
	var advanced struct {
		CurrentLayer string `json:"current_layer"`
		Revision     int64  `json:"revision"`
	}
	a.must(http.StatusOK, http.MethodPost, branchAdvance, map[string]any{"revision": 0}).decode(t, &advanced)
	if advanced.CurrentLayer != "full_time_part_time" || advanced.Revision != 1 {
		t.Fatalf("branch A advance=%+v", advanced)
	}
	var otherLayer string
	var otherRevision int64
	if err := a.st.Pool().QueryRow(t.Context(), `SELECT current_layer,revision FROM planning_layer_state WHERE scenario_id=$1`, second.ID).Scan(&otherLayer, &otherRevision); err != nil {
		t.Fatal(err)
	}
	if otherLayer != "full_time" || otherRevision != 0 {
		t.Fatalf("advancing branch A changed branch B: layer=%s revision=%d", otherLayer, otherRevision)
	}

	foreignAdmin := foreignScenarioAdminToken(t, a)
	if got := a.call(foreignAdmin, http.MethodPost, sourcePath, map[string]any{"request_id": "foreign-fork", "name": "Foreign", "version_id": layerVersionID}); got.code != http.StatusNotFound {
		t.Fatalf("foreign owner fork status=%d, want 404", got.code)
	}
	var history []map[string]any
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/scenarios/%d/history", scenario.ID), nil).decode(t, &history)
	if len(history) < 6 {
		t.Fatalf("reopened branch family contains %d versions, want shared source and two branches", len(history))
	}
}

func assertLayerVersionCount(t *testing.T, a *testAPI, scenarioID int64, want int) {
	t.Helper()
	var got int
	if err := a.st.Pool().QueryRow(t.Context(), `SELECT count(*) FROM planning_versions WHERE scenario_id=$1 AND kind='layer'`, scenarioID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("layer version count=%d, want %d", got, want)
	}
}

func scenarioRequest(requestID, name string, datasetVersionID, weightProfileID, seedValue int64) map[string]any {
	return map[string]any{
		"request_id": requestID, "name": name,
		"dataset_version_id": datasetVersionID,
		"weight_profile_id":  weightProfileID,
		"seed":               seedValue,
	}
}

func createScenarioTestWeightProfile(t *testing.T, a *testAPI, name string, weight float64) int64 {
	t.Helper()
	var out struct {
		ID int64 `json:"id"`
	}
	a.must(http.StatusCreated, http.MethodPost, "/api/weight-profiles", map[string]any{
		"name": name, "weights": map[string]float64{"gaps": weight},
	}).decode(t, &out)
	if out.ID <= 0 {
		t.Fatalf("weight profile returned invalid ID")
	}
	return out.ID
}

func postScenario(t *testing.T, a *testAPI, wantStatus int, body any) scenarioDTO {
	t.Helper()
	var out scenarioDTO
	a.must(wantStatus, http.MethodPost, "/api/scenarios", body).decode(t, &out)
	return out
}

func getScenario(t *testing.T, a *testAPI, id int64) scenarioDTO {
	t.Helper()
	var out scenarioDTO
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/scenarios/%d", id), nil).decode(t, &out)
	return out
}

func getScenarioVersions(t *testing.T, a *testAPI, id int64) []scenarioVersionDTO {
	t.Helper()
	var out []scenarioVersionDTO
	a.must(http.StatusOK, http.MethodGet, fmt.Sprintf("/api/scenarios/%d/versions", id), nil).decode(t, &out)
	return out
}

func assertScenarioDTO(t *testing.T, got, want scenarioDTO) {
	t.Helper()
	if got.Name != want.Name || got.DatasetVersionID != want.DatasetVersionID ||
		got.AcademicPeriod != want.AcademicPeriod || got.WeightProfileID != want.WeightProfileID || got.Seed != want.Seed {
		t.Errorf("scenario DTO fields do not match the submitted synthetic scenario")
	}
}

func assertSingleScenarioRoot(t *testing.T, versions []scenarioVersionDTO, scenarioID, rootID int64) {
	t.Helper()
	if len(versions) != 1 {
		t.Fatalf("scenario %d has %d versions, want one root", scenarioID, len(versions))
	}
	if versions[0].ID != rootID || versions[0].ScenarioID != scenarioID || versions[0].Kind != "root" {
		t.Errorf("scenario %d version list does not contain its single root", scenarioID)
	}
}

func foreignScenarioAdminToken(t *testing.T, a *testAPI) string {
	t.Helper()
	const foreignLogin = "foreign-admin-synthetic"
	row, err := a.st.CreateUser(t.Context(), db.CreateUserParams{
		Login: foreignLogin, PasswordHash: "synthetic-test-password-hash", Role: auth.RoleAdmin,
	})
	if err != nil {
		t.Fatalf("create synthetic foreign admin: %v", err)
	}
	tokens := auth.NewTokens([]byte(strings.Repeat("k", 32)), time.Hour)
	token, _, err := tokens.Issue(auth.Principal{UserID: row.ID, Login: row.Login, Role: row.Role})
	if err != nil {
		t.Fatalf("issue synthetic foreign admin token: %v", err)
	}
	return token
}
