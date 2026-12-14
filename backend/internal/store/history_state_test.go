package store_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPlanningVersionStateSnapshotsAndDeduplicates(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	fixture := newFixture(ctx, t, s.Queries)

	user, err := s.Queries.CreateUser(ctx, db.CreateUserParams{Login: "history-owner", PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "History Owner"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := s.Queries.CreateWeightProfile(ctx, db.CreateWeightProfileParams{Name: "history-profile", Weights: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.EnsureAcademicPeriod(ctx, "history-test"); err != nil {
		t.Fatal(err)
	}
	datasetID, err := s.Queries.CreateDatasetVersion(ctx, "history-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.PutDatasetSnapshot(ctx, db.PutDatasetSnapshotParams{DatasetVersionID: datasetID, Snapshot: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	var scenarioID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		VALUES($1,'history-test','History test',$2,$3,'{}',1) RETURNING id`, user.ID, datasetID, profile.ID).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	rootID, err := s.Queries.CreateScenarioRoot(ctx, scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	var rootRecord int64
	var rootKind string
	if err := s.Pool().QueryRow(ctx, `SELECT state.record_id,record.record_kind FROM planning_version_states state
		JOIN planning_state_records record ON record.id=state.record_id WHERE state.version_id=$1`, rootID).Scan(&rootRecord, &rootKind); err != nil {
		t.Fatal(err)
	}
	if rootKind != "snapshot" {
		t.Fatalf("root record kind=%q, want snapshot", rootKind)
	}

	var layerID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id)
		VALUES($1,$2,'layer','full_time',$3) RETURNING id`, scenarioID, rootID, fixture.schedule.ID).Scan(&layerID); err != nil {
		t.Fatal(err)
	}
	var layerRecord int64
	var layerHash, layerKind string
	var layerPayload []byte
	if err := s.Pool().QueryRow(ctx, `SELECT state.record_id,record.content_hash,record.record_kind,restore_planning_state(record.id)
		FROM planning_version_states state JOIN planning_state_records record ON record.id=state.record_id WHERE state.version_id=$1`, layerID).
		Scan(&layerRecord, &layerHash, &layerKind, &layerPayload); err != nil {
		t.Fatal(err)
	}
	if layerKind != "snapshot" {
		t.Fatalf("canonical layer record kind=%q, want snapshot", layerKind)
	}
	if _, err := s.Pool().Exec(ctx, `INSERT INTO planning_approvals(scenario_id,version_id,approved_by) VALUES($1,$2,$3)`, scenarioID, layerID, user.ID); err != nil {
		t.Fatal(err)
	}
	var approvalRecordKind string
	if err := s.Pool().QueryRow(ctx, `SELECT record.record_kind FROM planning_state_checkpoints checkpoint
		JOIN planning_state_records record ON record.id=checkpoint.record_id
		WHERE checkpoint.version_id=$1 AND checkpoint.reason='approval'`, layerID).Scan(&approvalRecordKind); err != nil {
		t.Fatal(err)
	}
	if approvalRecordKind != "snapshot" {
		t.Fatalf("approval checkpoint kind=%q, want snapshot", approvalRecordKind)
	}
	var assignments map[string]json.RawMessage
	if err := json.Unmarshal(layerPayload, &assignments); err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 {
		t.Fatalf("restored assignments=%d, want 1", len(assignments))
	}

	var duplicateID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,schedule_id)
		VALUES($1,$2,'manual',$3) RETURNING id`, scenarioID, layerID, fixture.schedule.ID).Scan(&duplicateID); err != nil {
		t.Fatal(err)
	}
	var duplicateRecord, duplicateRecordHash int64
	if err := s.Pool().QueryRow(ctx, `SELECT first_state.record_id,second_state.record_id FROM planning_version_states first_state
		JOIN planning_version_states second_state ON second_state.version_id=$2 WHERE first_state.version_id=$1`, layerID, duplicateID).
		Scan(&duplicateRecord, &duplicateRecordHash); err != nil {
		t.Fatal(err)
	}
	if duplicateRecord != duplicateRecordHash {
		t.Fatalf("identical state records differ: %d != %d", duplicateRecord, duplicateRecordHash)
	}
	if layerHash == "" {
		t.Fatal("snapshot content hash is empty")
	}
	if err := s.Pool().QueryRow(ctx, `SELECT restore_planning_state(record_id) FROM planning_version_states WHERE version_id=$1`, duplicateID).Scan(&layerPayload); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx, `UPDATE planning_state_records SET payload='{}' WHERE id=$1`, layerRecord); err == nil {
		t.Fatal("immutable state record accepted an update")
	}
	calendarSchedule, err := s.Queries.CreateSchedule(ctx, "same placements, changed calendar")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.UpsertAssignment(ctx, db.UpsertAssignmentParams{
		ScheduleID: calendarSchedule.ID, LessonID: fixture.lesson.ID, Day: 1, Period: 3,
		Parity: db.ParityEvery, RoomID: pgtype.Int8{Int64: fixture.room.ID, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.SetTeachingCalendar(ctx, db.SetTeachingCalendarParams{
		ID: calendarSchedule.ID, TeachingCalendar: []byte(`{"Config":{"Weeks":[1,2],"FirstCycle":"B"}}`),
	}); err != nil {
		t.Fatal(err)
	}
	var differentCalendarVersion int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,schedule_id)
		VALUES($1,$2,'result',$3) RETURNING id`, scenarioID, duplicateID, calendarSchedule.ID).Scan(&differentCalendarVersion); err != nil {
		t.Fatal(err)
	}
	var calendarRecordKind string
	if err := s.Pool().QueryRow(ctx, `SELECT record.record_kind FROM planning_version_states state
		JOIN planning_state_records record ON record.id=state.record_id WHERE state.version_id=$1`, differentCalendarVersion).Scan(&calendarRecordKind); err != nil {
		t.Fatal(err)
	}
	if calendarRecordKind != "snapshot" {
		t.Fatalf("calendar change record kind=%q, want snapshot", calendarRecordKind)
	}
	if _, err := s.Pool().Exec(ctx, `ALTER TABLE planning_state_records DISABLE TRIGGER immutable_planning_state_record`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := s.Pool().Exec(ctx, `ALTER TABLE planning_state_records ENABLE TRIGGER immutable_planning_state_record`); err != nil {
			t.Errorf("reenable immutable history trigger: %v", err)
		}
	}()
	if _, err := s.Pool().Exec(ctx, `UPDATE planning_state_records SET payload='{}' WHERE id=$1`, layerRecord); err != nil {
		t.Fatal(err)
	}
	if err := s.Pool().QueryRow(ctx, `SELECT restore_planning_state($1)`, layerRecord).Scan(&layerPayload); err == nil {
		t.Fatal("corrupted state restored without a hash error")
	}
}

func TestPlanningStateDeltaRatioAndDepthBoundaries(t *testing.T) {
	t.Run("delta at or below thirty percent", func(t *testing.T) {
		assertPlanningDeltaRatio(t, 5, true)
	})
	t.Run("snapshot above thirty percent", func(t *testing.T) {
		assertPlanningDeltaRatio(t, 3, false)
	})

	s := storetest.New(t)
	ctx := t.Context()
	fixture := newFixture(ctx, t, s.Queries)
	scenarioID, _, rootID := createHistoryScenario(t, s, fixture, "history-depth", 5)
	var parentID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id)
		VALUES($1,$2,'layer','full_time',$3) RETURNING id`, scenarioID, rootID, fixture.schedule.ID).Scan(&parentID); err != nil {
		t.Fatal(err)
	}
	for step := int16(1); step <= 21; step++ {
		day := int16((step-1)/16 + 1)
		period := int16((step-1)%16 + 1)
		if _, err := s.Pool().Exec(ctx, `UPDATE assignments SET day=$2,period=$3 WHERE schedule_id=$1 AND lesson_id=$4`,
			fixture.schedule.ID, day, period, fixture.lesson.ID); err != nil {
			t.Fatal(err)
		}
		var versionID int64
		if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,schedule_id)
			VALUES($1,$2,'result',$3) RETURNING id`, scenarioID, parentID, fixture.schedule.ID).Scan(&versionID); err != nil {
			t.Fatal(err)
		}
		var kind string
		var depth int
		var recordID int64
		if err := s.Pool().QueryRow(ctx, `SELECT record.id,record.record_kind,record.delta_depth
			FROM planning_version_states state JOIN planning_state_records record ON record.id=state.record_id
			WHERE state.version_id=$1`, versionID).Scan(&recordID, &kind, &depth); err != nil {
			t.Fatal(err)
		}
		if step <= 20 {
			if kind != "delta" || depth != int(step) {
				t.Fatalf("step %d record=(%s,%d), want delta depth %d", step, kind, depth, step)
			}
		} else if kind != "snapshot" || depth != 0 {
			t.Fatalf("step %d record=(%s,%d), want depth-limited snapshot", step, kind, depth)
		}
		var restored []byte
		if err := s.Pool().QueryRow(ctx, `SELECT restore_planning_state($1)`, recordID).Scan(&restored); err != nil {
			t.Fatalf("restore step %d: %v", step, err)
		}
		parentID = versionID
	}
}

func assertPlanningDeltaRatio(t *testing.T, assignmentCount int, wantDelta bool) {
	t.Helper()
	s := storetest.New(t)
	ctx := t.Context()
	fixture := newFixture(ctx, t, s.Queries)
	scenarioID, datasetID, rootID := createHistoryScenario(t, s, fixture, "history-ratio", assignmentCount)
	var layerID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id)
		VALUES($1,$2,'layer','full_time',$3) RETURNING id`, scenarioID, rootID, fixture.schedule.ID).Scan(&layerID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx, `UPDATE assignments SET day=1,period=1 WHERE schedule_id=$1 AND lesson_id=$2`, fixture.schedule.ID, fixture.lesson.ID); err != nil {
		t.Fatal(err)
	}
	var versionID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,schedule_id)
		VALUES($1,$2,'result',$3) RETURNING id`, scenarioID, layerID, fixture.schedule.ID).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	var parentRecordID int64
	if err := s.Pool().QueryRow(ctx, `SELECT record_id FROM planning_version_states WHERE version_id=$1`, layerID).Scan(&parentRecordID); err != nil {
		t.Fatal(err)
	}
	var fullSize, deltaSize int
	if err := s.Pool().QueryRow(ctx, `WITH parent AS (
		SELECT restore_planning_state($1::bigint) AS state
	), current AS (
		SELECT load_planning_schedule_state($2::bigint,$3::bigint) AS state
	)
	SELECT octet_length(parent.state::text),
	       octet_length(jsonb_build_object('upsert',jsonb_build_object($4::text,current.state->$4::text),'remove','[]'::jsonb)::text)
		FROM parent CROSS JOIN current`, parentRecordID, fixture.schedule.ID, datasetID, strconv.FormatInt(fixture.lesson.ID, 10)).Scan(&fullSize, &deltaSize); err != nil {
		t.Fatal(err)
	}
	withinLimit := deltaSize*100 <= fullSize*30
	if withinLimit != wantDelta {
		t.Fatalf("delta ratio %d/%d within 30%% = %v, want %v", deltaSize, fullSize, withinLimit, wantDelta)
	}
	wantKind := "snapshot"
	if wantDelta {
		wantKind = "delta"
	}
	var actualKind string
	if err := s.Pool().QueryRow(ctx, `SELECT record.record_kind FROM planning_version_states state
		JOIN planning_state_records record ON record.id=state.record_id WHERE state.version_id=$1`, versionID).Scan(&actualKind); err != nil {
		t.Fatal(err)
	}
	if actualKind != wantKind {
		t.Fatalf("record kind=%s for delta ratio %d/%d, want %s", actualKind, deltaSize, fullSize, wantKind)
	}
}

func createHistoryScenario(t *testing.T, s *store.Store, fixture fixture, suffix string, assignmentCount int) (scenarioID, datasetID, rootID int64) {
	t.Helper()
	ctx := t.Context()
	for seq := int16(2); seq <= int16(assignmentCount); seq++ {
		lesson, err := s.Queries.CreateLesson(ctx, db.CreateLessonParams{CurriculumItemID: fixture.item.ID, Seq: seq})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Queries.UpsertAssignment(ctx, db.UpsertAssignmentParams{ScheduleID: fixture.schedule.ID, LessonID: lesson.ID,
			Day: 0, Period: seq, Parity: db.ParityEvery, RoomID: pgtype.Int8{Int64: fixture.room.ID, Valid: true}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Queries.UpsertAssignment(ctx, db.UpsertAssignmentParams{ScheduleID: fixture.schedule.ID, LessonID: fixture.lesson.ID,
		Day: 0, Period: 1, Parity: db.ParityEvery, RoomID: pgtype.Int8{Int64: fixture.room.ID, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.EnsureAcademicPeriod(ctx, "history-"+suffix); err != nil {
		t.Fatal(err)
	}
	datasetID, err := s.Queries.CreateDatasetVersion(ctx, "history-"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.PutDatasetSnapshot(ctx, db.PutDatasetSnapshotParams{DatasetVersionID: datasetID, Snapshot: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	user, err := s.Queries.CreateUser(ctx, db.CreateUserParams{Login: "owner-" + suffix, PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "History Owner"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := s.Queries.CreateWeightProfile(ctx, db.CreateWeightProfileParams{Name: "profile-" + suffix, Weights: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		VALUES($1,$2,$2,$3,$4,'{}',1) RETURNING id`, user.ID, "request-"+suffix, datasetID, profile.ID).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	rootID, err = s.Queries.CreateScenarioRoot(ctx, scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	return scenarioID, datasetID, rootID
}

func TestCompactedHistoryRestoresScheduleAndProtectsCurrentLayer(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	fixture := newFixture(ctx, t, s.Queries)
	if err := s.Queries.EnsureAcademicPeriod(ctx, "compaction-test"); err != nil {
		t.Fatal(err)
	}
	datasetID, err := s.Queries.CreateDatasetVersion(ctx, "compaction-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SnapshotActiveInput(ctx, s.Queries, datasetID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx, `UPDATE schedules SET dataset_version_id=$2 WHERE id=$1`, fixture.schedule.ID, datasetID); err != nil {
		t.Fatal(err)
	}
	user, err := s.Queries.CreateUser(ctx, db.CreateUserParams{Login: "compact-owner", PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "Compact Owner"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := s.Queries.CreateWeightProfile(ctx, db.CreateWeightProfileParams{Name: "compact-profile", Weights: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	var scenarioID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		VALUES($1,'compact-test','Compact test',$2,$3,'{}',1) RETURNING id`, user.ID, datasetID, profile.ID).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	rootID, err := s.Queries.CreateScenarioRoot(ctx, scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	var versionID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id)
		VALUES($1,$2,'layer','full_time',$3) RETURNING id`, scenarioID, rootID, fixture.schedule.ID).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx, `INSERT INTO planning_layer_state(scenario_id,parent_schedule_id,current_version_id) VALUES($1,$2,$3)`, scenarioID, fixture.schedule.ID, versionID); err != nil {
		t.Fatal(err)
	}
	if count, err := s.CompactHistory(ctx, 10); err != nil || count != 0 {
		t.Fatalf("compact current layer schedule: count=%d err=%v", count, err)
	}
	if _, err := s.Pool().Exec(ctx, `UPDATE schedules SET teaching_calendar='{"Config":{"Weeks":[1]}}' WHERE id=$1`, fixture.schedule.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx, `UPDATE planning_layer_state SET parent_schedule_id=NULL WHERE scenario_id=$1`, scenarioID); err != nil {
		t.Fatal(err)
	}
	if count, err := s.CompactHistory(ctx, 10); err != nil || count != 0 {
		t.Fatalf("compact schedule with changed calendar: count=%d err=%v", count, err)
	}
	if _, err := s.Pool().Exec(ctx, `UPDATE schedules SET teaching_calendar=NULL WHERE id=$1`, fixture.schedule.ID); err != nil {
		t.Fatal(err)
	}
	if count, err := s.CompactHistory(ctx, 10); err != nil || count != 1 {
		t.Fatalf("compact history schedule: count=%d err=%v", count, err)
	}
	var assignmentCount int
	if err := s.Pool().QueryRow(ctx, `SELECT count(*) FROM assignments WHERE schedule_id=$1`, fixture.schedule.ID).Scan(&assignmentCount); err != nil {
		t.Fatal(err)
	}
	if assignmentCount != 0 {
		t.Fatalf("compacted assignment rows=%d, want 0", assignmentCount)
	}
	p, err := s.LoadProblemVersion(ctx, datasetID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSchedule(ctx, s.Queries, p, fixture.schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	lesson, ok := p.LessonIndex(domain.LessonID(fixture.lesson.ID))
	if !ok {
		t.Fatal("fixture lesson missing from dataset snapshot")
	}
	a := got.Assignment(lesson)
	if !a.Placed || a.Slot.Day != domain.Day(1) || a.Slot.Period != 3 {
		t.Fatalf("restored assignment=%+v", a)
	}
}

func TestArchivedPlanningStateSkipsUnplacedOccurrences(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	fixture := newFixture(ctx, t, s.Queries)
	second, err := s.Queries.CreateLesson(ctx, db.CreateLessonParams{CurriculumItemID: fixture.item.ID, Seq: 2})
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.Queries.CreateUser(ctx, db.CreateUserParams{Login: "archived-history-owner", PasswordHash: "synthetic", Role: db.UserRoleAdmin, DisplayName: "Archived History Owner"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := s.Queries.CreateWeightProfile(ctx, db.CreateWeightProfileParams{Name: "archived-history-profile", Weights: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.EnsureAcademicPeriod(ctx, "archived-history-test"); err != nil {
		t.Fatal(err)
	}
	datasetID, err := s.Queries.CreateDatasetVersion(ctx, "archived-history-test")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(map[string]any{"Input": map[string]any{
		"Lessons": []map[string]int64{{"ID": fixture.lesson.ID}, {"ID": second.ID}},
		"Rooms":   []map[string]int64{{"ID": fixture.room.ID}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.PutDatasetSnapshot(ctx, db.PutDatasetSnapshotParams{DatasetVersionID: datasetID, Snapshot: snapshot}); err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.ArchiveSchedule(ctx, db.ArchiveScheduleParams{ID: fixture.schedule.ID, DatasetVersionID: pgtype.Int8{Int64: datasetID, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	placements := []engine.Assignment{
		{Placed: true, Slot: domain.Slot{Day: domain.Monday, Period: 2, Parity: domain.EveryWeek}, Room: 0, Pinned: true},
		{Room: engine.None},
	}
	archived, err := json.Marshal(placements)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.PutArchivedAssignments(ctx, db.PutArchivedAssignmentsParams{ScheduleID: fixture.schedule.ID, Placements: archived}); err != nil {
		t.Fatal(err)
	}
	if err := s.Queries.ClearActivePlacements(ctx); err != nil {
		t.Fatal(err)
	}
	var scenarioID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_scenarios(owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed)
		VALUES($1,'archived-history-test','Archived history',$2,$3,'{}',1) RETURNING id`, user.ID, datasetID, profile.ID).Scan(&scenarioID); err != nil {
		t.Fatal(err)
	}
	rootID, err := s.Queries.CreateScenarioRoot(ctx, scenarioID)
	if err != nil {
		t.Fatal(err)
	}
	var versionID int64
	if err := s.Pool().QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id)
		VALUES($1,$2,'layer','full_time',$3) RETURNING id`, scenarioID, rootID, fixture.schedule.ID).Scan(&versionID); err != nil {
		t.Fatal(err)
	}
	var stateRaw []byte
	if err := s.Pool().QueryRow(ctx, `SELECT restore_planning_state(state.record_id) FROM planning_version_states state WHERE state.version_id=$1`, versionID).Scan(&stateRaw); err != nil {
		t.Fatal(err)
	}
	var state map[string]json.RawMessage
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 {
		t.Fatalf("archived placements=%d, want only the placed occurrence", len(state))
	}
	if _, ok := state[strconv.FormatInt(fixture.lesson.ID, 10)]; !ok {
		t.Fatalf("missing stable lesson ID %d in restored archived state", fixture.lesson.ID)
	}
	if _, ok := state[strconv.FormatInt(second.ID, 10)]; ok {
		t.Fatalf("unplaced lesson ID %d must not be stored", second.ID)
	}
}
