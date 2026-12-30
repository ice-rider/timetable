package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func TestMCPLocalAgentReadsDomainAndCannotInterfereWithOtherOwners(t *testing.T) {
	a := newTestAPI(t)
	var bearer string
	actor := store.Actor{Type: db.ActorTypeHuman, ID: "mcp-synthetic-test"}
	grant, err := auth.CreateMCPAgent(t.Context(), a.st, actor, "mcp-local-test", "Synthetic agent", time.Hour,
		func(value string) error { bearer = value; return nil })
	if err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(a.st, auth.Config{Secret: []byte(strings.Repeat("k", 32))}, nil)
	web, agent, err := NewApplication(Deps{Store: a.st, Auth: svc}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(handler http.Handler, method, path, credential, origin string, message any) response {
		t.Helper()
		raw, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(raw))
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		if credential != "" {
			r.Header.Set("Authorization", "Bearer "+credential)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, r)
		return response{code: resp.Code, body: resp.Body.Bytes()}
	}
	rpc := func(method string, params any) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
	}
	list := rpc("tools/list", map[string]any{})
	if v := call(agent, http.MethodPost, "/mcp", a.admin, "", list); v.code != http.StatusUnauthorized {
		t.Fatalf("admin JWT gave MCP access: %d", v.code)
	}
	if v := call(agent, http.MethodPost, "/mcp", bearer, "http://example.test", list); v.code != http.StatusForbidden {
		t.Fatalf("foreign Origin permitted: %d", v.code)
	}
	if v := call(web, http.MethodPost, "/mcp", bearer, "", list); v.code != http.StatusNotFound {
		t.Fatalf("web listener exposed MCP: %d", v.code)
	}
	if v := call(web, http.MethodGet, "/api/groups", bearer, "", nil); v.code != http.StatusUnauthorized {
		t.Fatalf("agent token granted web login: %d", v.code)
	}
	init := rpc("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "synthetic-mcp-client", "version": "0.1"}})
	if v := call(agent, http.MethodPost, "/mcp", bearer, "", init); v.code != http.StatusOK {
		t.Fatalf("MCP init status %d: %s", v.code, v.body)
	}
	var catalog struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Annotations struct {
					ReadOnly bool `json:"readOnlyHint"`
				} `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	catalogue := call(agent, http.MethodPost, "/mcp", bearer, "", list)
	catalogue.decode(t, &catalog)
	var tools []string
	for _, tool := range catalog.Result.Tools {
		tools = append(tools, tool.Name)
		if tool.Name == "list_scenarios" && !tool.Annotations.ReadOnly {
			t.Fatal("scheduling read not annotated as read-only")
		}
	}
	for _, name := range []string{"list_runs", "create_scenario", "apply_draft_moves", "restore_version", "evaluate_moves"} {
		if !slices.Contains(tools, name) {
			t.Fatalf("missing documented tool %q", name)
		}
	}
	for _, name := range []string{"run_sql", "delete_schedule", "approve_version", "replace_dataset", "shell"} {
		if slices.Contains(tools, name) {
			t.Fatalf("unsafe tool is advertised: %q", name)
		}
	}
	type result struct {
		IsError bool           `json:"isError"`
		Data    map[string]any `json:"structuredContent"`
	}
	invoke := func(name string, args map[string]any) result {
		t.Helper()
		v := call(agent, http.MethodPost, "/mcp", bearer, "", rpc("tools/call", map[string]any{"name": name, "arguments": args}))
		if v.code != http.StatusOK {
			t.Fatalf("tool %s status %d: %s", name, v.code, v.body)
		}
		var out struct {
			Result result `json:"result"`
		}
		v.decode(t, &out)
		return out.Result
	}
	a.h = web
	const key = "synthetic-mcp"
	a.must(http.StatusOK, http.MethodPut, "/api/group-calendars/"+key, calendar.GroupCalendar{
		Key: key, StartDate: "2027-02-01", EndDate: "2027-02-14",
		Weeks: []int{1, 2}, WeekStarts: map[int]string{1: "2027-02-01", 2: "2027-02-08"},
		FirstCycle: "A", Confirmed: true,
	})
	portable := seed.PortableDataset{
		Format: seed.PortableFormat, Version: seed.PortableVersion, Name: "MCP synthetic workload",
		ExactWeeks: true, SemesterWeeks: 2, TimeGrid: seed.PortableTimeGrid{Days: 5, PeriodsPerDay: 2},
		Periods:         []seed.PortablePeriod{{Number: 1, Start: "08:30", End: "10:00"}, {Number: 2, Start: "10:10", End: "11:40"}},
		Buildings:       []seed.PortableBuilding{{Key: "b", Name: "Building"}},
		Rooms:           []seed.PortableRoom{{Key: "r", Building: "b", Name: "Room", Type: "lecture", Capacity: 40, SourceStatus: "available"}},
		RoomTypes:       []seed.PortableRoomType{{Code: "lecture", Name: "Lecture"}},
		Teachers:        []seed.PortableTeacher{{Key: "t", FullName: "Synthetic Teacher"}},
		Disciplines:     []seed.PortableDiscipline{{Key: "d", Name: "Synthetic subject"}},
		Groups:          []seed.PortableGroup{{Key: "g", Size: 10, StudyForm: "full_time", EducationLevel: "bachelor", Course: 1, CalendarKey: key}},
		CurriculumItems: []seed.PortableCurriculumItem{{Discipline: "d", Kind: db.LessonKindLecture, Teacher: "t", RoomType: "lecture", SemesterHours: 2, Audience: []seed.PortableAudience{{Group: "g"}}}},
	}
	dataset := importPortable(t, a, portable, "MCP synthetic")
	profile := createScenarioTestWeightProfile(t, a, "MCP synthetic profile", 1)
	human := postScenario(t, a, http.StatusCreated, scenarioRequest("human-mcp-test", "Human scenario", dataset.DatasetVersionID, profile, 21))
	read := invoke("get_scenario", map[string]any{"scenario_id": human.ID})
	if read.IsError || read.Data == nil || read.Data["can_manage"] != false {
		t.Fatalf("cross-owner read: %+v", read)
	}
	input := map[string]any{"scenario_id": human.ID, "layer": "full_time", "duration_seconds": 1,
		"expected_scenario_revision": 0, "expected_parent_schedule_id": 0}
	if got := invoke("start_run", input); !got.IsError {
		t.Fatal("agent could start work in a human scenario")
	}
	made := invoke("create_scenario", scenarioRequest("agent-mcp-test", "Agent scenario", dataset.DatasetVersionID, profile, 21))
	if made.IsError || made.Data == nil {
		t.Fatalf("create own scenario: %+v", made)
	}
	input["scenario_id"] = made.Data["id"]
	input["expected_scenario_revision"] = 99
	if got := invoke("start_run", input); !got.IsError {
		t.Fatal("agent's stale revision was accepted")
	}
	input["expected_scenario_revision"] = 0
	started := invoke("start_run", input)
	if started.IsError || started.Data == nil {
		t.Fatalf("owned start failed: %+v", started)
	}
	jobID, ok := started.Data["id"].(string)
	if !ok || jobID == "" {
		t.Fatal("missing durable run ID")
	}
	run := invoke("get_run", map[string]any{"run_id": jobID})
	if run.IsError || run.Data == nil {
		t.Fatalf("get own run: %+v", run)
	}
	row, ok := run.Data["run"].(map[string]any)
	if !ok {
		t.Fatalf("invalid run data: %+v", run.Data)
	}
	initiator, ok := row["initiator"].(map[string]any)
	if !ok || initiator["type"] != "agent" || initiator["display_name"] != "Synthetic agent" || grant.Principal.UserID <= 0 {
		t.Fatalf("run did not retain the real agent identity: %+v", initiator)
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
		job, err := a.st.GetScheduleJob(t.Context(), jobID)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status == "completed" {
			break
		}
		if job.Status == "failed" || time.Now().After(deadline) {
			t.Fatalf("agent run did not finish: %s: %s", job.Status, job.Error.String)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if changed, err := auth.RevokeMCPAgent(t.Context(), a.st, actor, "mcp-local-test"); err != nil || !changed {
		t.Fatal(err)
	}
	if v := call(agent, http.MethodPost, "/mcp", bearer, "", list); v.code != http.StatusUnauthorized {
		t.Fatalf("revoked credential status %d", v.code)
	}
}
