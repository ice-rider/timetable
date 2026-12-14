package seed_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestActivationRollsBackWorkingSetAndSchedule(t *testing.T) {
	st := storetest.New(t)
	ctx := t.Context()
	original := seed.Build()
	if _, err := seed.Load(ctx, st, original); err != nil {
		t.Fatal(err)
	}
	schedule, err := st.CreateSchedule(ctx, "synthetic rollback fixture")
	if err != nil {
		t.Fatal(err)
	}
	if schedule.DatasetVersionID.Valid || schedule.Archived {
		t.Fatalf("fixture schedule unexpectedly versioned: %+v", schedule)
	}
	if err := st.Queries.UpsertAssignment(ctx, db.UpsertAssignmentParams{
		ScheduleID: schedule.ID, LessonID: 1, Day: 1, Period: 1,
		Parity: db.ParityEvery, RoomID: pgtype.Int8{Int64: 1, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	beforeCounts := tableCounts(ctx, t, st)
	var beforePlacements int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM assignments WHERE schedule_id = $1", schedule.ID).Scan(&beforePlacements); err != nil {
		t.Fatal(err)
	}
	var beforeActive pgtype.Int8
	if err := st.Pool().QueryRow(ctx, "SELECT dataset_version_id FROM active_dataset WHERE singleton").Scan(&beforeActive); err != nil {
		t.Fatal(err)
	}

	changed := seed.Build()
	changed.Groups[0].Size++
	version, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic next", seed.PortableFromDataset(changed, "synthetic fixture"))
	if err != nil {
		t.Fatal(err)
	}
	constraint := fmt.Sprintf("ALTER TABLE dataset_snapshots ADD CONSTRAINT reject_activation_snapshot CHECK (dataset_version_id <> %d) NOT VALID", version)
	if _, err := st.Pool().Exec(ctx, constraint); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.ActivateVersion(ctx, st, seed.Actor, version); err == nil {
		t.Fatal("expected activation failure after archival/working-set changes began")
	}
	if _, err := st.Pool().Exec(ctx, "ALTER TABLE dataset_snapshots DROP CONSTRAINT reject_activation_snapshot"); err != nil {
		t.Fatal(err)
	}

	afterCounts := tableCounts(ctx, t, st)
	if !reflect.DeepEqual(beforeCounts, afterCounts) {
		t.Fatalf("working-set counts changed after rollback: before=%v after=%v", beforeCounts, afterCounts)
	}
	var afterPlacements int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM assignments WHERE schedule_id = $1", schedule.ID).Scan(&afterPlacements); err != nil {
		t.Fatal(err)
	}
	var afterActive pgtype.Int8
	if err := st.Pool().QueryRow(ctx, "SELECT dataset_version_id FROM active_dataset WHERE singleton").Scan(&afterActive); err != nil {
		t.Fatal(err)
	}
	rolledBackSchedule, err := st.Queries.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if beforePlacements != 1 || afterPlacements != beforePlacements || beforeActive != afterActive || rolledBackSchedule.Archived || rolledBackSchedule.DatasetVersionID.Valid {
		t.Fatalf("rollback changed active pointer, schedule, or assignments: placements %d -> %d, active %+v -> %+v, schedule %+v", beforePlacements, afterPlacements, beforeActive, afterActive, rolledBackSchedule)
	}

	if _, err := seed.ActivateVersion(ctx, st, seed.Actor, version); err != nil {
		t.Fatalf("activation after removing injected failure: %v", err)
	}
	var archivedVersion pgtype.Int8
	if err := st.Pool().QueryRow(ctx, "SELECT dataset_version_id FROM schedules WHERE id = $1 AND archived", schedule.ID).Scan(&archivedVersion); err != nil {
		t.Fatal(err)
	}
	if !archivedVersion.Valid {
		t.Fatal("legacy schedule was not archived with its generated prior version")
	}
	if _, err := st.LoadProblemVersion(ctx, archivedVersion.Int64); err != nil {
		t.Fatalf("load prior dataset version: %v", err)
	}
	var archivedAssignments int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM archived_assignments WHERE schedule_id = $1", schedule.ID).Scan(&archivedAssignments); err != nil {
		t.Fatal(err)
	}
	if archivedAssignments != 1 {
		t.Fatalf("archived assignments=%d, want 1", archivedAssignments)
	}
}

func TestActivationProtectsAccountLinks(t *testing.T) {
	st := storetest.New(t)
	ctx := t.Context()
	fixture := seed.Build()
	if _, err := seed.Load(ctx, st, fixture); err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(ctx, db.CreateUserParams{Login: "linked", PasswordHash: "test", Role: db.UserRoleStudent, DisplayName: "sample"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Pool().Exec(ctx, "UPDATE users SET group_id=1 WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	id, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic", seed.PortableFromDataset(fixture, "test"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.ActivateVersion(ctx, st, seed.Actor, id); !errors.Is(err, seed.ErrLinkedAccounts) {
		t.Fatalf("activation error: %v", err)
	}
	var linked int64
	if err := st.Pool().QueryRow(ctx, "SELECT group_id FROM users WHERE id=$1", user.ID).Scan(&linked); err != nil || linked != 1 {
		t.Fatal("lost linked group")
	}
}

func TestSeedReplacementRefusesImmutableScenarioHistory(t *testing.T) {
	st := storetest.New(t)
	ctx := t.Context()
	dataset := seed.Build()
	if _, err := seed.Load(ctx, st, dataset); err != nil {
		t.Fatal(err)
	}
	versionID, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic history version", seed.PortableFromDataset(dataset, "synthetic history"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Queries.PutDatasetSnapshot(ctx, db.PutDatasetSnapshotParams{DatasetVersionID: versionID, Snapshot: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(ctx, db.CreateUserParams{Login: "history-seed-guard", PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "History Seed Guard"})
	if err != nil {
		t.Fatal(err)
	}
	var profileID int64
	if err := st.Pool().QueryRow(ctx, `SELECT id FROM weight_profiles ORDER BY id LIMIT 1`).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	var scenarioID int64
	if err := st.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		SELECT $1,'seed-guard','Seed guard',$2,id,weights,11 FROM weight_profiles WHERE id=$3 RETURNING id`, user.ID, versionID, profileID).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Queries.CreateScenarioRoot(ctx, scenarioID); err != nil {
		t.Fatal(err)
	}
	before := tableCounts(ctx, t, st)
	var schedulesBefore int
	if err := st.Pool().QueryRow(ctx, `SELECT count(*) FROM schedules`).Scan(&schedulesBefore); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Load(ctx, st, dataset); !errors.Is(err, seed.ErrScenarioHistoryExists) {
		t.Fatalf("seed replacement error=%v, want immutable history refusal", err)
	}
	if after := tableCounts(ctx, t, st); !reflect.DeepEqual(before, after) {
		t.Fatalf("seed reset changed reference data: before=%v after=%v", before, after)
	}
	var schedulesAfter int
	if err := st.Pool().QueryRow(ctx, `SELECT count(*) FROM schedules`).Scan(&schedulesAfter); err != nil {
		t.Fatal(err)
	}
	if schedulesAfter != schedulesBefore {
		t.Fatalf("seed reset changed schedule count: before=%d after=%d", schedulesBefore, schedulesAfter)
	}
}
