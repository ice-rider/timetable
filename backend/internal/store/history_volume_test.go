package store_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
	"github.com/jackc/pgx/v5"
)

// This is a storage-level workload and not an HTTP/browser or pilot test.
// Each manual version retains its own schedule, just like a real edit.
func TestSyntheticHistoryVolume(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	pool := s.Pool()
	f := newFixture(ctx, t, s.Queries)
	scenarioID, datasetID, rootID := createHistoryScenario(t, s, f, "volume", 8)
	var ownerID int64
	if err := pool.QueryRow(ctx, "SELECT owner_id FROM planning_scenarios WHERE id=$1", scenarioID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	actor := store.Actor{Type: db.ActorTypeHuman, ID: strconv.FormatInt(ownerID, 10)}
	type historyVersion struct {
		id, schedule int64
	}
	var layer historyVersion
	layer.schedule = f.schedule.ID
	if err := pool.QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,layer,schedule_id)
		VALUES($1,$2,'layer','full_time',$3) RETURNING id`, scenarioID, rootID, layer.schedule).Scan(&layer.id); err != nil {
		t.Fatal(err)
	}
	versions := []historyVersion{{id: rootID}, layer}
	edit := func(parent historyVersion, scenario int64, step int) historyVersion {
		t.Helper()
		var v historyVersion
		day, period := 1+((step-1)/16)%6, 1+(step-1)%16
		change := store.Change{Entity: "assignment", EntityID: strconv.FormatInt(f.lesson.ID, 10),
			After: map[string]any{"day": day, "period": period, "pinned": step > 96}, Reason: "synthetic history edit"}
		_, err := s.WithAudit(ctx, actor, change, func(q *db.Queries, tx pgx.Tx, _ *store.Change) error {
			schedule, err := q.CreateSchedule(ctx, fmt.Sprintf("Synthetic edit %d", step))
			if err != nil {
				return err
			}
			v.schedule = schedule.ID
			if _, err := tx.Exec(ctx, `INSERT INTO assignments (schedule_id, lesson_id, day, period, parity, room_id, pinned, duration, weeks, alternating_with)
				SELECT $1, lesson_id, day, period, parity, room_id, pinned, duration, weeks, alternating_with
				FROM assignments WHERE schedule_id=$2`, v.schedule, parent.schedule); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE assignments SET day=$3, period=$4, pinned=$5 WHERE schedule_id=$1 AND lesson_id=$2`,
				v.schedule, f.lesson.ID, day, period, step > 96)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return fmt.Errorf("updated %d assignments", tag.RowsAffected())
			}
			return tx.QueryRow(ctx, `INSERT INTO planning_versions(scenario_id,parent_id,kind,schedule_id)
				VALUES($1,$2,'manual',$3) RETURNING id`, scenario, parent.id, v.schedule).Scan(&v.id)
		})
		if err != nil {
			t.Fatalf("edit %d: %v", step, err)
		}
		versions = append(versions, v)
		return v
	}

	main := layer
	for step := 1; step <= 40; step++ {
		main = edit(main, scenarioID, step)
	}
	forkFrom := main
	branch, _, err := planning.Fork(ctx, s, actor, planning.ForkInput{
		OwnerID: ownerID, RequestID: "volume-branch", Name: "Synthetic branch", ScenarioID: scenarioID, VersionID: main.id,
	})
	if err != nil {
		t.Fatal(err)
	}
	fork := historyVersion{id: branch.RootVersionID, schedule: main.schedule}
	versions = append(versions, fork)
	var forkParent int64
	if err := pool.QueryRow(ctx, "SELECT parent_id FROM planning_versions WHERE id=$1", fork.id).Scan(&forkParent); err != nil || forkParent != main.id {
		t.Fatalf("fork parent=%d want %d: %v", forkParent, main.id, err)
	}
	for step := 41; step <= 70; step++ {
		main = edit(main, scenarioID, step)
	}
	for step := 71; step <= 100; step++ {
		fork = edit(fork, branch.ID, step)
	}

	var restoredBytes int64
	var restoreSum, restoreMax time.Duration
	for _, v := range versions {
		started := time.Now()
		var restored []byte
		if err := pool.QueryRow(ctx, `SELECT restore_planning_state(record_id)::text
			FROM planning_version_states WHERE version_id=$1`, v.id).Scan(&restored); err != nil {
			t.Fatalf("restore version %d: %v", v.id, err)
		}
		elapsed := time.Since(started)
		restoreSum += elapsed
		restoreMax = max(restoreMax, elapsed)
		restoredBytes += int64(len(restored))
		want := "{}"
		if v.schedule != 0 {
			if err := pool.QueryRow(ctx, "SELECT load_planning_schedule_state($1,$2)::text", v.schedule, datasetID).Scan(&want); err != nil {
				t.Fatalf("reference version %d: %v", v.id, err)
			}
		}
		if string(restored) != want {
			t.Fatalf("restored version %d differs from its stored schedule %d", v.id, v.schedule)
		}
	}

	var deltas, snapshots, deltaBytes, snapshotBytes int64
	var maxDepth int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE record_kind='delta'), count(*) FILTER(WHERE record_kind='snapshot'),
		COALESCE(sum(octet_length(payload::text)) FILTER(WHERE record_kind='delta'),0),
		COALESCE(sum(octet_length(payload::text)) FILTER(WHERE record_kind='snapshot'),0), max(delta_depth)
		FROM planning_state_records WHERE dataset_version_id=$1`, datasetID).
		Scan(&deltas, &snapshots, &deltaBytes, &snapshotBytes, &maxDepth); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 103 || deltas == 0 || snapshots < 2 || maxDepth > 20 {
		t.Fatalf("versions=%d deltas=%d snapshots=%d max_depth=%d", len(versions), deltas, snapshots, maxDepth)
	}
	if deltaBytes+snapshotBytes >= restoredBytes {
		t.Fatalf("stored JSON %d is not smaller than full-copy reference %d", deltaBytes+snapshotBytes, restoredBytes)
	}
	t.Logf("versions=%d (100 edits, fork at #%d) snapshots=%d bytes=%d deltas=%d bytes=%d full_copy_json_bytes=%d depth=%d restore_total=%s restore_max=%s",
		len(versions), forkFrom.id, snapshots, snapshotBytes, deltas, deltaBytes, restoredBytes, maxDepth, restoreSum, restoreMax)

	for _, relation := range []string{"planning_state_records", "planning_version_states", "planning_state_checkpoints", "planning_versions", "audit_log", "assignments", "schedules"} {
		var tableBytes, indexBytes int64
		if err := pool.QueryRow(ctx, "SELECT pg_table_size($1::regclass), pg_indexes_size($1::regclass)", relation).Scan(&tableBytes, &indexBytes); err != nil {
			t.Fatal(err)
		}
		t.Logf("relation=%s table_bytes=%d index_bytes=%d", relation, tableBytes, indexBytes)
	}

	// Simulate 100 overwritten live-search checkpoints; only the last two rewind
	// points may be readable. This does not execute job lifecycle or pinning APIs.
	const jobID = "synthetic-history-volume"
	if _, err := pool.Exec(ctx, `INSERT INTO schedule_jobs(id,name,status,budget_seconds)
		VALUES($1,'Synthetic search','running',1)`, jobID); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 100; i++ {
		if err := s.RotateSearchCheckpoint(ctx, db.RotateSearchCheckpointParams{
			JobID: jobID, Latest: []byte(strconv.Itoa(i)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ReadSearchCheckpoints(ctx, jobID)
	if err != nil || string(got.Latest) != "100" || string(got.Previous) != "99" {
		t.Fatalf("rolling checkpoint latest=%q previous=%q: %v", got.Latest, got.Previous, err)
	}
	var actualCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM planning_versions WHERE scenario_id IN ($1,$2)",
		scenarioID, branch.ID).Scan(&actualCount); err != nil || actualCount != len(versions) {
		t.Fatalf("rolling checkpoints changed history count to %d (want %d): %v", actualCount, len(versions), err)
	}
}
