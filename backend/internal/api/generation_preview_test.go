package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

func TestPinnedPreviewIsAnExplicitImmutableHistoryEvent(t *testing.T) {
	a := newTestAPI(t)
	dataset := importPortable(t, a, seed.PortableFromDataset(seed.Build(), "synthetic preview dataset"), "synthetic-preview-period")
	weightID := createScenarioTestWeightProfile(t, a, "synthetic preview weights", 1)
	scenario := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-preview", "Synthetic preview", dataset.DatasetVersionID, weightID, 111))
	id := strings.Repeat("a", 32)
	first := &generation.Preview{
		Days: 2, PeriodsPerDay: 4, Placed: 1, SoftPenalty: 8,
		Lessons: []generation.PreviewLesson{{ID: 1, Placed: true, Period: 1, Discipline: "Synthetic subject"}},
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Pool().Exec(t.Context(), `INSERT INTO schedule_jobs(id,name,status,budget_seconds,scenario_id,layer,preview)
        VALUES($1,'synthetic preview','running',1,$2,'full_time',$3)`, id, scenario.ID, raw); err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Pool().Exec(t.Context(), `UPDATE planning_layer_state SET active_job_id=$2 WHERE scenario_id=$1`, scenario.ID, id); err != nil {
		t.Fatal(err)
	}
	jobPath := "/api/schedule-jobs/" + id
	historyPath := fmt.Sprintf("/api/scenarios/%d/history", scenario.ID)
	var live jobView
	for range 2 {
		a.must(http.StatusOK, http.MethodGet, jobPath, nil).decode(t, &live)
	}
	if live.BestRevision != previewRevision(first) {
		t.Fatalf("polling revision = %s; expected stable canonical revision", live.BestRevision)
	}
	var history []planning.Version
	a.must(http.StatusOK, http.MethodGet, historyPath, nil).decode(t, &history)
	if len(history) != 1 {
		t.Fatalf("polling added history: %+v", history)
	}

	open := func(revision string) response {
		return a.do(http.MethodPost, jobPath+"/previews", map[string]string{"best_revision": revision})
	}
	if r := open(strings.Repeat("b", 64)); r.code != http.StatusConflict || r.errCode() != "preview_stale" {
		t.Fatalf("stale revision status/body = %d %s", r.code, r.body)
	}
	out := make(chan response, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); out <- open(live.BestRevision) }()
	}
	wg.Wait()
	close(out)
	var versionID int64
	for r := range out {
		if r.code != http.StatusOK {
			t.Fatalf("pin status/body = %d %s", r.code, r.body)
		}
		var pinned pinnedPreview
		r.decode(t, &pinned)
		if pinned.VersionID <= 0 || (versionID != 0 && pinned.VersionID != versionID) {
			t.Fatalf("idempotent pin returned unexpected version #%d", pinned.VersionID)
		}
		versionID = pinned.VersionID
	}
	a.must(http.StatusOK, http.MethodGet, historyPath, nil).decode(t, &history)
	if len(history) != 2 || history[1].ID != versionID || history[1].PreviewJobID != id ||
		history[1].BestRevision != live.BestRevision || history[1].Placed == nil || *history[1].Placed != 1 ||
		history[1].SoftPenalty == nil || *history[1].SoftPenalty != 8 ||
		history[1].ParentID == nil || *history[1].ParentID != scenario.RootVersionID {
		t.Fatalf("preview history mismatch: %+v", history)
	}

	first.Lessons[0].Period = 2
	newRevision := previewRevision(first)
	raw, err = json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Pool().Exec(t.Context(), `UPDATE schedule_jobs SET preview=$2 WHERE id=$1`, id, raw); err != nil {
		t.Fatal(err)
	}
	// A changed live preview cannot change the prior snapshot.
	oldPreviewPath := jobPath + "/previews/" + live.BestRevision
	var read pinnedPreview
	a.must(http.StatusOK, http.MethodGet, oldPreviewPath, nil).decode(t, &read)
	var original generation.Preview
	if err = json.Unmarshal(read.Preview, &original); err != nil || original.Lessons[0].Period != 1 {
		t.Fatalf("previous snapshot changed: %+v %v", original, err)
	}
	replay := open(live.BestRevision)
	if replay.code != http.StatusOK {
		t.Fatalf("replay of prior revision returned %d %s", replay.code, replay.body)
	}
	var again pinnedPreview
	replay.decode(t, &again)
	if again.VersionID != versionID {
		t.Fatalf("replay created #%d instead of #%d", again.VersionID, versionID)
	}

	foreign := foreignScenarioAdminToken(t, a)
	if r := a.call(foreign, http.MethodGet, oldPreviewPath, nil); r.code != http.StatusNotFound {
		t.Fatalf("foreign pinned preview is visible: %d", r.code)
	}
	if r := a.call(foreign, http.MethodPost, jobPath+"/previews", map[string]string{"best_revision": newRevision}); r.code != http.StatusNotFound {
		t.Fatalf("foreign admin pinned a preview: %d", r.code)
	}
	if r := a.call(a.student, http.MethodGet, oldPreviewPath, nil); r.code != http.StatusForbidden {
		t.Fatalf("student preview response = %d", r.code)
	}
	approvePath := fmt.Sprintf("/api/scenarios/%d/versions/%d/approve", scenario.ID, versionID)
	if r := a.do(http.MethodPost, approvePath, nil); r.code != http.StatusConflict || r.errCode() != "version_incomplete" {
		t.Fatalf("preview was approvable: %d %s", r.code, r.body)
	}

	// Distinct revisions can be pinned after the old one; only an explicit
	// opening creates an event. No old snapshot is evicted at the cap.
	for i := 1; i <= maxPinnedPreviewsPerJob; i++ {
		first.SoftPenalty = float64(20 + i)
		raw, err = json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.st.Pool().Exec(t.Context(), `UPDATE schedule_jobs SET preview=$2 WHERE id=$1`, id, raw); err != nil {
			t.Fatal(err)
		}
		r := open(previewRevision(first))
		if i == maxPinnedPreviewsPerJob {
			if r.code != http.StatusConflict || r.errCode() != "preview_limit" {
				t.Fatalf("cap status/body = %d %s", r.code, r.body)
			}
		} else if r.code != http.StatusOK {
			t.Fatalf("pin changed revision status/body = %d %s", r.code, r.body)
		}
	}
	a.must(http.StatusOK, http.MethodGet, oldPreviewPath, nil)
}
