package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/runs"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

func TestRunsKeepInitiatorOwnerStoppingActorAndFrozenInputsSeparate(t *testing.T) {
	a := newTestAPI(t)
	ctx := t.Context()
	version := importPortable(t, a, seed.PortableFromDataset(seed.Build(), "synthetic journal load"), "synthetic journal period")
	profileID := createScenarioTestWeightProfile(t, a, "synthetic profile at start", 1)
	scenario := postScenario(t, a, http.StatusCreated, scenarioRequest("synthetic-journal-owner", "Synthetic owner", version.DatasetVersionID, profileID, 12))
	agent, err := a.st.CreateUser(ctx, db.CreateUserParams{Login: "isolated-journal-agent", PasswordHash: "unused", Role: auth.RoleAIAgent})
	if err != nil {
		t.Fatal(err)
	}
	activeID := strings.Repeat("a", 32)
	oldID := strings.Repeat("b", 32)
	foreignID := strings.Repeat("c", 32)
	actor := store.Actor{Type: db.ActorTypeAiAgent, ID: strconv.FormatInt(agent.ID, 10)}
	err = a.st.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO schedule_jobs (id,name,status,budget_seconds,seed,scenario_id,layer,created_at)
			VALUES ($1,'active','queued',30,-1,$2,'full_time','2026-09-10 10:00:00Z'),
				($3,'legacy','completed',30,7,$2,'full_time','2026-09-10 09:00:00Z')`, activeID, scenario.ID, oldID); err != nil {
			return err
		}
		if err := store.RecordRunAccepted(ctx, tx, actor, activeID, a.adminID, 0, scenario.RootVersionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schedule_jobs (id,name,status,budget_seconds,seed,created_at)
			VALUES ($1,'agent-owned','queued',0,1,'2026-09-10 08:00:00Z')`, foreignID); err != nil {
			return err
		}
		return store.RecordRunAccepted(ctx, tx, actor, foreignID, agent.ID, 0, 0)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.RecordRunInputs(ctx, activeID, &version.DatasetVersionID, map[string]float64{"gaps": 18}, &profileID, "synthetic profile at start"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Pool().Exec(ctx, `UPDATE schedule_jobs SET weights_snapshot='{"gaps":9}' WHERE id=$1`, activeID); err != nil {
		t.Fatal(err)
	}

	var page runs.Page
	a.must(http.StatusOK, http.MethodGet, "/api/runs?limit=1", nil).decode(t, &page)
	if len(page.Runs) != 1 || page.NextBefore != activeID || page.Runs[0].ID != activeID {
		t.Fatalf("page=%+v", page)
	}
	path := fmt.Sprintf("/api/runs?scenario_id=%d&before=%s", scenario.ID, activeID)
	var legacy runs.Page
	a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &legacy)
	if len(legacy.Runs) != 1 || legacy.NextBefore != "" || legacy.Runs[0].ID != oldID || legacy.Runs[0].Initiator != nil || legacy.Runs[0].EffectiveWeights != nil {
		t.Fatalf("legacy page=%+v", legacy)
	}
	var foreign runs.RunDetail
	a.must(http.StatusOK, http.MethodGet, "/api/runs/"+foreignID, nil).decode(t, &foreign)
	if foreign.Run.Initiator == nil || foreign.Run.Initiator.Type != "agent" || foreign.Run.CanManage || foreign.Run.Owner == nil || foreign.Run.Owner.ID != actor.ID {
		t.Fatalf("admin read of agent's attempt=%+v", foreign)
	}
	if denied := a.call(a.student, http.MethodGet, "/api/runs", nil); denied.code != http.StatusForbidden {
		t.Fatalf("student journal status=%d", denied.code)
	}

	for range 2 {
		a.must(http.StatusOK, http.MethodPost, "/api/schedule-jobs/"+activeID+"/stop", nil)
	}
	var detail runs.RunDetail
	a.must(http.StatusOK, http.MethodGet, "/api/runs/"+activeID, nil).decode(t, &detail)
	run := detail.Run
	if !run.CanManage || run.Owner == nil || run.Owner.ID != strconv.FormatInt(a.adminID, 10) ||
		run.Initiator == nil || run.Initiator.ID != actor.ID || run.Initiator.Type != "agent" ||
		run.Stopper == nil || run.Stopper.Type != "human" || run.Stopper.ID != run.Owner.ID {
		t.Fatalf("actor attribution=%+v", run)
	}
	if run.Dataset == nil || run.Dataset.ID != version.DatasetVersionID || run.Dataset.AcademicPeriod != "synthetic journal period" ||
		run.EffectiveWeights["gaps"] != 18 || run.Seed != nil || run.SeedExact != "18446744073709551615" {
		t.Fatalf("reproduction inputs=%+v", run)
	}
	count := 0
	for _, event := range detail.Events {
		if event.Kind == "stopped" {
			count++
			if event.Actor == nil || event.Actor.ID != run.Owner.ID {
				t.Fatalf("stop event=%+v", event)
			}
		}
	}
	if count != 1 {
		t.Fatalf("duplicate/missing stop event: %+v", detail.Events)
	}
}
