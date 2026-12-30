package planning

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/hard"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Restore errors distinguish stale requests, busy scenarios, incompatible source versions, and constraint conflicts.
var (
	ErrRestoreStale      = errors.New("scenario revision changed")
	ErrRestoreActiveJob  = errors.New("scenario generation is still active")
	ErrRestoreOpenDraft  = errors.New("scenario has an uncommitted draft")
	ErrRestoreNeedsFork  = errors.New("restore crosses a saved layer boundary or calendar; create a fork")
	ErrRestoreUnsettled  = errors.New("the current layer has a result that is not yet fixed")
	ErrRestoreNoSchedule = errors.New("source version has no restorable schedule")
	ErrRestoreCurrent    = errors.New("source version is already current")
	ErrRestoreConflicts  = errors.New("restored placements would violate current hard constraints")
)

// RestoreInput identifies the owner's source version and the scenario revision it may restore against.
type RestoreInput struct {
	OwnerID, ScenarioID, SourceVersionID int64
	ExpectedRevision                     int64
}

// RestoreResult identifies the new version and schedule and records which saved version supplied them.
type RestoreResult struct {
	ScenarioID            int64                 `json:"scenario_id"`
	VersionID             int64                 `json:"version_id"`
	ScheduleID            int64                 `json:"schedule_id"`
	RestoredFromVersionID int64                 `json:"restored_from_version_id"`
	Revision              int64                 `json:"revision"`
	Layer                 engine.StudyFormLayer `json:"layer"`
	Complete              bool                  `json:"complete"`
}

type restoreNode struct {
	kind     string
	layer    pgtype.Text
	schedule pgtype.Int8
	vuc      pgtype.Int8
	complete bool
	warnings []byte
}

func readRestoreNode(ctx context.Context, tx pgx.Tx, scenario, version int64) (restoreNode, error) {
	var v restoreNode
	err := tx.QueryRow(ctx, `SELECT kind,layer,schedule_id,vuc_version_id,complete,warnings FROM planning_versions
		WHERE scenario_id=$1 AND id=$2`, scenario, version).
		Scan(&v.kind, &v.layer, &v.schedule, &v.vuc, &v.complete, &v.warnings)
	return v, err
}

// RestoreVersion copies a compatible saved version into a new immutable child
// of the current node. It neither rewinds planning_layer_state.current_layer
// nor transfers any approval. Older-layer results may instead seed a fork.
func RestoreVersion(ctx context.Context, st *store.Store, actor store.Actor, in RestoreInput) (RestoreResult, error) {
	var out RestoreResult
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_version", Reason: "restore saved schedule as a new version"},
		func(q *db.Queries, tx pgx.Tx, event *store.Change) error {
			var currentVersion, dataset, revision int64
			var currentLayer string
			var activeJob *string
			var parentSchedule, vuc pgtype.Int8
			if err := tx.QueryRow(ctx, `SELECT sc.dataset_version_id,st.current_version_id,st.revision,st.current_layer,
				st.active_job_id,st.parent_schedule_id,st.vuc_version_id
				FROM planning_scenarios sc JOIN planning_layer_state st ON st.scenario_id=sc.id
				WHERE sc.id=$1 AND sc.owner_id=$2 FOR UPDATE OF st`, in.ScenarioID, in.OwnerID).
				Scan(&dataset, &currentVersion, &revision, &currentLayer, &activeJob, &parentSchedule, &vuc); err != nil {
				return err
			}
			if revision != in.ExpectedRevision {
				return ErrRestoreStale
			}
			if activeJob != nil {
				return ErrRestoreActiveJob
			}
			var hasDraft bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM planning_drafts WHERE scenario_id=$1)`, in.ScenarioID).Scan(&hasDraft); err != nil {
				return err
			}
			if hasDraft {
				return ErrRestoreOpenDraft
			}
			source, err := readRestoreNode(ctx, tx, in.ScenarioID, in.SourceVersionID)
			if err != nil {
				return err
			}
			if !source.schedule.Valid || !source.layer.Valid || source.kind == "root" || source.kind == "preview" {
				return ErrRestoreNoSchedule
			}
			if in.SourceVersionID == currentVersion {
				return ErrRestoreCurrent
			}
			current, err := readRestoreNode(ctx, tx, in.ScenarioID, currentVersion)
			if err != nil {
				return err
			}
			if !parentSchedule.Valid || parentSchedule != current.schedule || !current.layer.Valid {
				return ErrRestoreUnsettled
			}
			if source.layer != current.layer || source.vuc != vuc ||
				currentLayer == "complete" && source.layer.String != string(engine.LayerAllForms) {
				return ErrRestoreNeedsFork
			}
			active, err := q.ShareActiveDataset(ctx)
			if err != nil {
				return err
			}
			if !active.Valid || active.Int64 != dataset {
				return store.ErrDatasetChanged
			}
			// Schedule metadata and placements are tied to the selected source.
			// A lock prevents an archival or legacy direct write from racing the copy.
			locked, err := q.LockSchedule(ctx, source.schedule.Int64)
			if err != nil {
				return err
			}
			row, whole, _, err := store.ReadScheduleSnapshot(ctx, q, active, locked)
			if err != nil {
				return err
			}
			currentRow, err := q.GetSchedule(ctx, parentSchedule.Int64)
			if err != nil {
				return err
			}
			if row.Archived || currentRow.Archived || row.DatasetVersionID != active || currentRow.DatasetVersionID != active {
				return store.ErrDatasetChanged
			}
			if !sameRestoreCalendar(row.TeachingCalendar, currentRow.TeachingCalendar) {
				return ErrRestoreNeedsFork
			}
			layer := engine.StudyFormLayer(source.layer.String)
			forms, err := layer.Forms()
			if err != nil {
				return ErrRestoreNeedsFork
			}
			projected, err := engine.FilterScheduleStudyForms(whole, forms...)
			if err != nil {
				return ErrRestoreConflicts
			}
			for i, lesson := range whole.P.Lessons {
				if _, exists := projected.P.LessonIndex(lesson.ID); !exists && whole.Assignment(int32(i)).Placed {
					return ErrRestoreConflicts
				}
			}
			for _, violation := range hard.Check(projected, nil) {
				if violation.Rule != hard.H7Completeness && violation.Strictness == hard.Hard {
					return ErrRestoreConflicts
				}
			}

			remaining := hard.OutstandingLessonIDs(projected)
			missing, surplus, _ := hard.SemesterWorkloadCoverage(projected)
			complete := source.complete && len(remaining) == 0 && missing == 0
			calendarJSON := row.TeachingCalendar
			if projected.Semester != nil {
				complete = complete && projected.Semester.CalendarsConfirmed(projected.P) && !projected.Semester.ReviewRequired
				// Approval reads this field for explicit surplus confirmation.
				// Retain the greater safe value, including plans not represented by
				// exact per-course counters in legacy snapshots.
				var snapshot engine.SemesterSnapshot
				if err := json.Unmarshal(calendarJSON, &snapshot); err != nil {
					return err
				}
				snapshot.PlannedSurplusHours = max(snapshot.PlannedSurplusHours, surplus, projected.Semester.PlannedSurplusHours)
				calendarJSON, err = json.Marshal(snapshot)
				if err != nil {
					return err
				}
			}
			var warnings []string
			if err := json.Unmarshal(source.warnings, &warnings); err != nil {
				return err
			}
			if !complete {
				warnings = append(warnings, "Восстановленная версия неполная или требует проверки.")
			}
			scheduleID, err := copyRestoreSchedule(ctx, q, tx, row, whole, calendarJSON)
			if err != nil {
				return err
			}
			remainingJSON, err := json.Marshal(remaining)
			if err != nil {
				return err
			}
			warningsJSON, err := json.Marshal(warnings)
			if err != nil {
				return err
			}
			var versionID int64
			if err := tx.QueryRow(ctx, `INSERT INTO planning_versions
				(scenario_id,parent_id,kind,layer,schedule_id,vuc_version_id,remaining_lesson_ids,warnings,complete,restored_from_version_id)
				VALUES($1,$2,'restore',$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
				in.ScenarioID, currentVersion, layer, scheduleID, vuc, remainingJSON, warningsJSON, complete, in.SourceVersionID).Scan(&versionID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE planning_layer_state SET parent_schedule_id=$2,current_version_id=$3,revision=revision+1,updated_at=now()
				WHERE scenario_id=$1 AND revision=$4 AND current_version_id=$5 AND active_job_id IS NULL`,
				in.ScenarioID, scheduleID, versionID, revision, currentVersion)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrRestoreStale
			}
			out = RestoreResult{in.ScenarioID, versionID, scheduleID, in.SourceVersionID, revision + 1, layer, complete}
			event.EntityID = strconv.FormatInt(versionID, 10)
			event.Before = map[string]int64{"version_id": currentVersion, "schedule_id": parentSchedule.Int64}
			event.After = out
			event.Diff = map[string]any{
				"action": "restore", "scenario_id": in.ScenarioID, "previous_version_id": currentVersion,
				"previous_schedule_id": parentSchedule.Int64, "restored_from_version_id": in.SourceVersionID,
				"source_schedule_id": source.schedule.Int64, "version_id": versionID, "schedule_id": scheduleID, "revision": out.Revision,
			}
			return nil
		})
	if err != nil {
		return RestoreResult{}, err
	}
	return out, nil
}

func sameRestoreCalendar(source, current []byte) bool {
	if len(source) == 0 || len(current) == 0 {
		return len(source) == len(current)
	}
	var a, b engine.SemesterSnapshot
	return json.Unmarshal(source, &a) == nil && json.Unmarshal(current, &b) == nil &&
		reflect.DeepEqual(a.Config, b.Config) && reflect.DeepEqual(a.MoreDays, b.MoreDays)
}

func copyRestoreSchedule(ctx context.Context, q *db.Queries, tx pgx.Tx, base db.Schedule, s *engine.Schedule, calendar []byte) (int64, error) {
	out, err := q.CreateSchedule(ctx, base.Name+" · восстановлено")
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE schedules SET dataset_version_id=$2, teaching_calendar=$3, weight_profile_id=$4,
		weights_snapshot=$5 WHERE id=$1`, out.ID, base.DatasetVersionID, calendar, base.WeightProfileID, base.WeightsSnapshot); err != nil {
		return 0, err
	}
	if err := store.CopyScheduleHistoryPreferences(ctx, tx, base.ID, out.ID); err != nil {
		return 0, err
	}
	for i, lesson := range s.P.Lessons {
		a := s.Assignment(int32(i))
		if !a.Placed {
			continue
		}
		room := pgtype.Int8{}
		if a.Room != engine.None {
			room = pgtype.Int8{Int64: int64(s.P.Rooms[a.Room].ID), Valid: true}
		}
		params := db.UpsertAssignmentParams{
			ScheduleID: out.ID, LessonID: int64(lesson.ID), Day: int16(a.Slot.Day), Period: int16(a.Slot.Period),
			Parity: db.Parity(a.Slot.Parity.String()), RoomID: room, Pinned: a.Pinned,
		}
		if err := store.WriteAssignment(ctx, q, params, a); err != nil {
			return 0, store.MapError(err)
		}
	}
	return out.ID, nil
}
