package edit_test

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestDraftCommitPreservesLinkedPairAndParentLineage(t *testing.T) {
	ctx := t.Context()
	st := storetest.New(t)
	data := seed.Dataset{
		Days: 6, PeriodsPerDay: 4,
		Groups:      []seed.Group{{Name: "Synthetic", Size: 20, StudyForm: "full_time"}},
		Subgroups:   []seed.Subgroup{{Group: 0, Division: "lab", Part: 1, Size: 10}, {Group: 0, Division: "lab", Part: 2, Size: 10}},
		Teachers:    []seed.Teacher{{FullName: "Synthetic Teacher", ShortName: "ST", MaxLoad: 30}},
		Disciplines: []string{"Synthetic paired lesson"},
		Items: []seed.Item{
			{Discipline: 0, Kind: db.LessonKindLecture, Teacher: 0, LocationKind: string(domain.Online), SemesterHours: 16, Biweekly: 1, Audience: []seed.Member{{Group: 0, Division: "lab", Part: 1}}},
			{Discipline: 0, Kind: db.LessonKindLecture, Teacher: 0, LocationKind: string(domain.Online), SemesterHours: 16, Biweekly: 1, Audience: []seed.Member{{Group: 0, Division: "lab", Part: 2}}},
		},
	}
	if _, err := seed.Load(ctx, st, &data); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureAcademicPeriod(ctx, "linked draft pair"); err != nil {
		t.Fatal(err)
	}
	datasetID, err := st.CreateDatasetVersion(ctx, "linked draft pair")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SnapshotActiveInput(ctx, st.Queries, datasetID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetActiveDataset(ctx, pgtype.Int8{Int64: datasetID, Valid: true}); err != nil {
		t.Fatal(err)
	}
	profiles, err := st.ListWeightProfiles(ctx)
	if err != nil || len(profiles) == 0 {
		t.Fatalf("weight profiles: %d, %v", len(profiles), err)
	}
	user, err := st.CreateUser(ctx, db.CreateUserParams{Login: "linked-draft-owner", PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "Linked Draft Owner"})
	if err != nil {
		t.Fatal(err)
	}
	base, err := st.CreateSchedule(ctx, "linked pair base")
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.LoadProblem(ctx)
	if err != nil || len(p.Lessons) != 2 {
		t.Fatalf("problem has %d lessons, err=%v", len(p.Lessons), err)
	}
	var scenarioID int64
	if err := st.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		VALUES($1,'linked-draft-pair','Linked draft pair',$2,$3,$4,19) RETURNING id`, user.ID, datasetID, profiles[0].ID, profiles[0].Weights).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	rootID, err := st.CreateScenarioRoot(ctx, scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool().Exec(ctx, `INSERT INTO planning_layer_state(scenario_id,current_layer,parent_schedule_id,current_version_id) VALUES($1,'complete',$2,$3)`, scenarioID, base.ID, rootID); err != nil {
		t.Fatal(err)
	}
	first, second := p.Lessons[0].ID, p.Lessons[1].ID
	if err := st.InTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		for _, pair := range []struct {
			lesson, partner domain.LessonID
			parity          db.Parity
			weeks           int64
		}{{first, second, db.ParityOdd, 1}, {second, first, db.ParityEven, 2}} {
			if err := store.WriteAssignment(ctx, q, db.UpsertAssignmentParams{
				ScheduleID: base.ID, LessonID: int64(pair.lesson), Day: int16(domain.Monday), Period: 1, Parity: pair.parity,
			}, engine.Assignment{Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: 1, Parity: domain.OddWeek}, Room: engine.None,
				Weeks: uint64(pair.weeks), Duration: 1, AlternatingWith: pair.partner}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	svc := edit.New(st, nil, soft.DefaultWeights())
	draft, _, err := svc.MoveDraft(ctx, user.ID, base.ID, 0, []edit.Change{{Lesson: first, Slot: edit.Slot{Day: "TU", Period: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	materialized := materializedScheduleID(t, st, scenarioID)
	assertLinkedPair(t, st, materialized, first, second, domain.Tuesday, 2)
	draft, err = svc.UndoDraft(ctx, user.ID, base.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	draft, err = svc.RedoDraft(ctx, user.ID, base.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	versionID, scheduleID, err := svc.CommitDraft(ctx, admin, user.ID, base.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	assertLinkedPair(t, st, scheduleID, first, second, domain.Tuesday, 2)
	var parentID int64
	if err := st.Pool().QueryRow(ctx, `SELECT parent_id FROM planning_versions WHERE id=$1`, versionID).Scan(&parentID); err != nil {
		t.Fatal(err)
	}
	if parentID != rootID {
		t.Fatalf("manual child parent=%d, want base version %d", parentID, rootID)
	}
}

func assertLinkedPair(t *testing.T, st *store.Store, scheduleID int64, first, second domain.LessonID, day domain.Day, period int16) {
	t.Helper()
	rows, err := st.Pool().Query(t.Context(), `SELECT lesson_id,day,period,weeks,alternating_with FROM assignments WHERE schedule_id=$1 AND lesson_id=ANY($2) ORDER BY lesson_id`, scheduleID, []int64{int64(first), int64(second)})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	wantLessons := []domain.LessonID{first, second}
	for i, wantPartner := range []domain.LessonID{second, first} {
		if !rows.Next() {
			t.Fatalf("linked pair missing lesson %d", wantLessons[i])
		}
		var lessonID, partnerID int64
		var gotDay, gotPeriod int16
		var weeks int64
		if err := rows.Scan(&lessonID, &gotDay, &gotPeriod, &weeks, &partnerID); err != nil {
			t.Fatal(err)
		}
		wantWeeks := int64(1 << i)
		if lessonID != int64(wantLessons[i]) || partnerID != int64(wantPartner) || gotDay != int16(day) || gotPeriod != period || weeks != wantWeeks {
			t.Fatalf("linked placement[%d] lesson=%d partner=%d day=%d period=%d weeks=%d", i, lessonID, partnerID, gotDay, gotPeriod, weeks)
		}
	}
	if rows.Next() {
		t.Fatal("unexpected extra linked assignment")
	}
}
