package api

import (
	"fmt"
	"net/http"
	"strings"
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
