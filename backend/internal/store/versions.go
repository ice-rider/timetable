package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrArchived indicates that a write targeted a read-only archived schedule.
var ErrArchived = errors.New("archived schedule is read-only")

// ErrDatasetChanged indicates that the active input changed during generation.
var ErrDatasetChanged = errors.New("active dataset changed during generation")

type inputSnapshot struct {
	Input    engine.Input
	Periods  []db.Period
	Metadata json.RawMessage
}

func currentSnapshot(ctx context.Context, q *db.Queries) (inputSnapshot, error) {
	in, err := (&Store{Queries: q}).loadInput(ctx)
	if err != nil {
		return inputSnapshot{}, err
	}
	periods, err := q.ListPeriods(ctx)
	return inputSnapshot{Input: in, Periods: periods}, err
}

// A legacy assignment may name a room whose operational status was never
// confirmed. Preserve the historical reference without making that room a candidate.
func historicalSnapshot(ctx context.Context, q *db.Queries) (inputSnapshot, error) {
	in, err := (&Store{Queries: q}).loadInputWithHistoricalRooms(ctx, true)
	if err != nil {
		return inputSnapshot{}, err
	}
	periods, err := q.ListPeriods(ctx)
	if err != nil {
		return inputSnapshot{}, err
	}
	metadata, err := q.ProjectionMetadata(ctx)
	return inputSnapshot{Input: in, Periods: periods, Metadata: metadata}, err
}

func snapshotForStorage(ctx context.Context, q *db.Queries) (inputSnapshot, error) {
	snap, err := currentSnapshot(ctx, q)
	if err != nil {
		return inputSnapshot{}, err
	}
	snap.Metadata, err = q.ProjectionMetadata(ctx)
	return snap, err
}

func readSnapshot(ctx context.Context, q *db.Queries, id int64) (inputSnapshot, error) {
	data, err := q.GetDatasetSnapshot(ctx, id)
	if err != nil {
		return inputSnapshot{}, err
	}
	var snap inputSnapshot
	err = json.Unmarshal(data, &snap)
	return snap, err
}

// LoadActiveProblem holds a shared lock while resolving all local identifiers.
// Callers persisting a result later must compare the returned version at commit.
func (s *Store) LoadActiveProblem(ctx context.Context) (*engine.Problem, pgtype.Int8, error) {
	var input engine.Input
	var version pgtype.Int8
	err := s.InTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		var e error
		version, e = q.ShareActiveDataset(ctx)
		if e != nil {
			return e
		}
		input, e = (&Store{Queries: q}).loadInput(ctx)
		return e
	})
	if err != nil {
		return nil, version, err
	}
	p, err := engine.NewProblem(input)
	return p, version, err
}

// LoadProblemVersion resolves the original local IDs even after a later import.
func (s *Store) LoadProblemVersion(ctx context.Context, id int64) (*engine.Problem, error) {
	snap, err := readSnapshot(ctx, s.Queries, id)
	if err != nil {
		return nil, err
	}
	return engine.NewProblem(snap.Input)
}

func saveSnapshot(ctx context.Context, q *db.Queries, id int64, snap inputSnapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return q.PutDatasetSnapshot(ctx, db.PutDatasetSnapshotParams{DatasetVersionID: id, Snapshot: data})
}

// SnapshotActiveInput validates the current scheduling input and stores its snapshot under the given dataset version.
func SnapshotActiveInput(ctx context.Context, q *db.Queries, id int64) error {
	snap, err := snapshotForStorage(ctx, q)
	if err != nil {
		return err
	}
	if _, err = engine.NewProblem(snap.Input); err != nil {
		return err
	}
	return saveSnapshot(ctx, q, id, snap)
}

// ArchiveWorkingSet runs under the exclusive active_dataset lock, before any
// reference row is cleared. Preserve pre-versioning schedules and local edits.
func ArchiveWorkingSet(ctx context.Context, q *db.Queries, active pgtype.Int8) error {
	ids, err := q.LockCurrentSchedules(ctx)
	if err != nil {
		return err
	}
	snap, err := snapshotForStorage(ctx, q)
	if errors.Is(err, ErrNoTimeGrid) && len(ids) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	placements, err := archivePlacements(ctx, q, snap, ids)
	if errors.Is(err, errAssignmentRoomNotInInput) {
		// Only archival data can use this representation. The next active
		// problem is built again through the strict room loader.
		snap, err = historicalSnapshot(ctx, q)
		if err == nil {
			placements, err = archivePlacements(ctx, q, snap, ids)
		}
	}
	if err != nil {
		return err
	}
	period := "Не указан"
	if active.Valid {
		old, err := readSnapshot(ctx, q, active.Int64)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(old, snap) {
			period, err = q.GetVersionPeriod(ctx, active.Int64)
			if err != nil {
				return err
			}
			active.Valid = false
		}
	}
	if !active.Valid {

		if err := q.EnsureAcademicPeriod(ctx, period); err != nil {
			return err
		}
		id, err := q.CreateDatasetVersion(ctx, period)
		if err != nil {
			return err
		}
		if err = saveSnapshot(ctx, q, id, snap); err != nil {
			return err
		}
		active = pgtype.Int8{Int64: id, Valid: true}
	}
	for _, id := range ids {
		data := placements[id]
		if err = q.PutArchivedAssignments(ctx, db.PutArchivedAssignmentsParams{ScheduleID: id, Placements: data}); err != nil {
			return err
		}
		if err = q.ArchiveSchedule(ctx, db.ArchiveScheduleParams{ID: id, DatasetVersionID: active}); err != nil {
			return err
		}
	}
	return nil
}

func archivePlacements(ctx context.Context, q *db.Queries, snap inputSnapshot, ids []int64) (map[int64][]byte, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	p, err := engine.NewProblem(snap.Input)
	if err != nil {
		return nil, err
	}
	placements := make(map[int64][]byte, len(ids))
	for _, id := range ids {
		sch, err := LoadSchedule(ctx, q, p, id)
		if err != nil {
			return nil, fmt.Errorf("archive schedule %d: %w", id, err)
		}
		raw, err := json.Marshal(sch.Assignments())
		if err != nil {
			return nil, err
		}
		placements[id] = raw
	}
	return placements, nil
}

// ReadSchedule takes a consistent read across the active/archive boundary.
func (s *Store) ReadSchedule(ctx context.Context, id int64) (row db.Schedule, sch *engine.Schedule, periods []db.Period, err error) {
	err = s.InTx(ctx, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.ShareActiveDataset(ctx); err != nil {
			return err
		}
		var e error
		row, e = q.GetSchedule(ctx, id)
		if e != nil {
			return e
		}
		var snap inputSnapshot
		if row.Archived {
			snap, e = readSnapshot(ctx, q, row.DatasetVersionID.Int64)
		} else {
			snap, e = currentSnapshot(ctx, q)
		}
		if e != nil {
			return e
		}
		p, e := engine.NewProblem(snap.Input)
		if e != nil {
			return e
		}
		periods = snap.Periods
		sch, e = LoadSchedule(ctx, q, p, id)
		if !row.Archived && errors.Is(e, errAssignmentRoomNotInInput) {
			snap, e = historicalSnapshot(ctx, q)
			if e != nil {
				return e
			}
			p, e = engine.NewProblem(snap.Input)
			if e != nil {
				return e
			}
			periods = snap.Periods
			sch, e = LoadSchedule(ctx, q, p, id)
		}
		return e
	})
	return
}

// CompactHistory replaces assignment rows for immutable, version-linked schedules
// with their verified compact history state. It never compacts a current layer
// parent or a schedule used by a queued/running job.
func (s *Store) CompactHistory(ctx context.Context, limit int) (int, error) {
	if limit < 1 {
		return 0, errors.New("compaction limit must be positive")
	}
	compacted := 0
	err := s.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT schedule.id, schedule.dataset_version_id, state.record_id
			FROM schedules schedule
			JOIN LATERAL (
				SELECT version_state.record_id
				FROM planning_versions version
				JOIN planning_scenarios scenario ON scenario.id=version.scenario_id
				JOIN planning_version_states version_state ON version_state.version_id=version.id
				WHERE version.schedule_id=schedule.id
				  AND scenario.dataset_version_id=schedule.dataset_version_id
				ORDER BY version.id LIMIT 1
			) state ON true
			WHERE schedule.dataset_version_id IS NOT NULL
			  AND NOT EXISTS (SELECT 1 FROM compacted_schedule_states compacted WHERE compacted.schedule_id=schedule.id)
			  AND NOT EXISTS (SELECT 1 FROM planning_layer_state layer WHERE layer.parent_schedule_id=schedule.id)
			  AND NOT EXISTS (SELECT 1 FROM planning_drafts draft WHERE draft.base_schedule_id=schedule.id)
			  AND NOT EXISTS (SELECT 1 FROM schedule_jobs job WHERE job.status IN ('queued','running')
			      AND (job.schedule_id=schedule.id OR job.continue_from_schedule_id=schedule.id))
			  AND (EXISTS (SELECT 1 FROM assignments assignment WHERE assignment.schedule_id=schedule.id)
			       OR EXISTS (SELECT 1 FROM archived_assignments archived WHERE archived.schedule_id=schedule.id))
			ORDER BY schedule.id
			LIMIT $1 FOR UPDATE OF schedule SKIP LOCKED`, limit)
		if err != nil {
			return fmt.Errorf("select schedules for compaction: %w", err)
		}
		type candidate struct{ scheduleID, datasetID, recordID int64 }
		candidates := make([]candidate, 0, limit)
		for rows.Next() {
			var item candidate
			if err := rows.Scan(&item.scheduleID, &item.datasetID, &item.recordID); err != nil {
				rows.Close()
				return err
			}
			candidates = append(candidates, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, item := range candidates {
			var storedState, sourceState []byte
			var recordCalendarHash, scheduleCalendarHash string
			if err := tx.QueryRow(ctx, `SELECT restore_planning_state(record.id), load_planning_schedule_state($2,$3),
				record.calendar_hash, encode(digest(convert_to(COALESCE(schedule.teaching_calendar::text,''),'UTF8'),'sha256'),'hex')
				FROM planning_state_records record JOIN schedules schedule ON schedule.id=$2 WHERE record.id=$1`,
				item.recordID, item.scheduleID, item.datasetID).Scan(&storedState, &sourceState, &recordCalendarHash, &scheduleCalendarHash); err != nil {
				return fmt.Errorf("verify schedule %d before compaction: %w", item.scheduleID, err)
			}
			if string(storedState) != string(sourceState) || recordCalendarHash != scheduleCalendarHash {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO compacted_schedule_states(schedule_id,dataset_version_id,record_id) VALUES($1,$2,$3)`, item.scheduleID, item.datasetID, item.recordID); err != nil {
				return fmt.Errorf("mark schedule %d compacted: %w", item.scheduleID, err)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM assignments WHERE schedule_id=$1`, item.scheduleID); err != nil {
				return fmt.Errorf("remove compacted assignments for schedule %d: %w", item.scheduleID, err)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM archived_assignments WHERE schedule_id=$1`, item.scheduleID); err != nil {
				return fmt.Errorf("remove compacted archive for schedule %d: %w", item.scheduleID, err)
			}
			compacted++
		}
		return nil
	})
	return compacted, err
}
