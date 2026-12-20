package edit_test

import (
	"errors"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestDraftMaterializationUndoRedoCommitAndReject(t *testing.T) {
	st := storetest.New(t)
	ctx := t.Context()
	if _, err := seed.Load(ctx, st, seed.Build()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool().Exec(ctx, `UPDATE groups SET study_form='full_time' WHERE study_form=''`); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureAcademicPeriod(ctx, "draft materialization"); err != nil {
		t.Fatal(err)
	}
	datasetID, err := st.CreateDatasetVersion(ctx, "draft materialization")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SnapshotActiveInput(ctx, st.Queries, datasetID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetActiveDataset(ctx, pgtype.Int8{Int64: datasetID, Valid: true}); err != nil {
		t.Fatal(err)
	}
	activeDataset, err := st.ShareActiveDataset(ctx)
	if err != nil || !activeDataset.Valid {
		t.Fatalf("active dataset: id=%v err=%v", activeDataset, err)
	}
	profiles, err := st.ListWeightProfiles(ctx)
	if err != nil || len(profiles) == 0 {
		t.Fatalf("weight profiles: count=%d err=%v", len(profiles), err)
	}
	user, err := st.CreateUser(ctx, db.CreateUserParams{Login: "draft-materialization-owner", PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "Draft Owner"})
	if err != nil {
		t.Fatal(err)
	}
	base, err := st.CreateSchedule(ctx, "draft base")
	if err != nil {
		t.Fatal(err)
	}
	var scenarioID int64
	if err := st.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		VALUES($1,'draft-materialization','Draft materialization',$2,$3,$4,7) RETURNING id`, user.ID, activeDataset.Int64, profiles[0].ID, profiles[0].Weights).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	rootID, err := st.CreateScenarioRoot(ctx, scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool().Exec(ctx, `INSERT INTO planning_layer_state(scenario_id,current_layer,parent_schedule_id,current_version_id) VALUES($1,'complete',$2,$3)`, scenarioID, base.ID, rootID); err != nil {
		t.Fatal(err)
	}
	p, err := st.LoadProblem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var lesson domain.LessonID
	var room domain.RoomID
	var parity string
	for _, candidate := range p.Lessons {
		if candidate.RequiresRoom() && len(candidate.Rooms) == 0 {
			continue
		}
		lesson = candidate.ID
		if candidate.Biweekly {
			parity = "odd"
		} else {
			parity = "every"
		}
		if len(candidate.Rooms) > 0 {
			room = p.Rooms[candidate.Rooms[0]].ID
		}
		break
	}
	if lesson == 0 {
		t.Fatal("seed has no placeable lesson")
	}
	svc := edit.New(st, nil, soft.DefaultWeights())
	change := func(day string, period uint8) []edit.Change {
		return []edit.Change{{Lesson: lesson, Slot: edit.Slot{Day: day, Period: period, Parity: parity}, Room: room}}
	}
	var draft edit.Draft
	var revision int64
	for i := 0; i < 100; i++ {
		day, period := "TU", uint8(3)
		if i%2 == 1 {
			day, period = "WE", 4
		}
		draft, _, err = svc.MoveDraft(ctx, user.ID, base.ID, revision, change(day, period))
		if err != nil {
			t.Fatalf("move %d: %v", i+1, err)
		}
		revision = draft.Revision
	}
	draft, err = svc.ReadScenarioDraft(ctx, user.ID, scenarioID)
	if err != nil || draft.Revision != 100 || len(draft.Changes) != 1 {
		t.Fatalf("reloaded draft: revision=%d changes=%d err=%v", draft.Revision, len(draft.Changes), err)
	}
	if _, _, err := svc.MoveDraft(ctx, user.ID, base.ID, 0, change("TU", 3)); !errors.Is(err, edit.ErrDraftConflict) {
		t.Fatalf("stale tab move err=%v, want conflict", err)
	}
	firstMaterialized := materializedScheduleID(t, st, scenarioID)
	assertHiddenSchedule(t, st, firstMaterialized, true)
	if rows, err := st.ListSchedules(ctx); err != nil {
		t.Fatal(err)
	} else {
		for _, row := range rows {
			if row.ID == firstMaterialized {
				t.Fatal("hidden draft schedule appeared in public schedule list")
			}
		}
	}
	if _, err := st.GetSchedule(ctx, firstMaterialized); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("public schedule detail returned hidden row: %v", err)
	}

	for i := 0; i < 100; i++ {
		draft, err = svc.UndoDraft(ctx, user.ID, base.ID, draft.Revision)
		if err != nil {
			t.Fatalf("undo %d: %v", i+1, err)
		}
	}
	if id := materializedScheduleID(t, st, scenarioID); id != 0 {
		t.Fatalf("undo to empty draft retained materialized schedule %d", id)
	}
	assertHiddenSchedule(t, st, firstMaterialized, false)
	for i := 0; i < 100; i++ {
		draft, err = svc.RedoDraft(ctx, user.ID, base.ID, draft.Revision)
		if err != nil {
			t.Fatalf("redo %d: %v", i+1, err)
		}
	}
	committedMaterialized := materializedScheduleID(t, st, scenarioID)
	if committedMaterialized == 0 || committedMaterialized == firstMaterialized {
		t.Fatalf("redo did not create fresh materialization: old=%d new=%d", firstMaterialized, committedMaterialized)
	}
	versionID, scheduleID, err := svc.CommitDraft(ctx, admin, user.ID, base.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if scheduleID != committedMaterialized {
		t.Fatalf("commit schedule=%d, want promoted draft %d", scheduleID, committedMaterialized)
	}
	assertHiddenSchedule(t, st, scheduleID, false)
	var linkedSchedule int64
	if err := st.Pool().QueryRow(ctx, `SELECT schedule_id FROM planning_versions WHERE id=$1`, versionID).Scan(&linkedSchedule); err != nil {
		t.Fatal(err)
	}
	if linkedSchedule != scheduleID {
		t.Fatalf("version schedule=%d, want %d", linkedSchedule, scheduleID)
	}
	var versionCount int
	if err := st.Pool().QueryRow(ctx, `SELECT count(*) FROM planning_versions WHERE scenario_id=$1`, scenarioID).Scan(&versionCount); err != nil {
		t.Fatal(err)
	}
	if versionCount != 2 {
		t.Fatalf("100 draft moves produced %d versions, want root + one committed child", versionCount)
	}

	draft, _, err = svc.MoveDraft(ctx, user.ID, scheduleID, 0, change("WE", 4))
	if err != nil {
		t.Fatal(err)
	}
	rejectedMaterialized := materializedScheduleID(t, st, scenarioID)
	if err := svc.RejectDraft(ctx, user.ID, scheduleID, draft.Revision); err != nil {
		t.Fatal(err)
	}
	assertHiddenSchedule(t, st, rejectedMaterialized, false)
}

func materializedScheduleID(t *testing.T, st *store.Store, scenarioID int64) int64 {
	t.Helper()
	var id pgtype.Int8
	if err := st.Pool().QueryRow(t.Context(), `SELECT materialized_schedule_id FROM planning_drafts WHERE scenario_id=$1`, scenarioID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0
		}
		t.Fatal(err)
	}
	if id.Valid {
		return id.Int64
	}
	return 0
}

func assertHiddenSchedule(t *testing.T, st *store.Store, id int64, want bool) {
	t.Helper()
	var hidden bool
	if err := st.Pool().QueryRow(t.Context(), `SELECT hidden_draft FROM schedules WHERE id=$1`, id).Scan(&hidden); err != nil {
		if errors.Is(err, pgx.ErrNoRows) && !want {
			return
		}
		t.Fatal(err)
	}
	if hidden != want {
		t.Fatalf("schedule %d hidden_draft=%v, want %v", id, hidden, want)
	}
}
