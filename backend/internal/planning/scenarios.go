package planning

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrRequestConflict = errors.New("request_id already used with different parameters")
var errReplay = errors.New("scenario already created")
var errForkReplay = errors.New("scenario branch already created")
var errApprovalReplay = errors.New("scenario version already approved")
var ErrIncompleteVersion = errors.New("only a complete saved version can be approved")

type Scenario struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	DatasetVersionID int64  `json:"dataset_version_id"`
	AcademicPeriod   string `json:"academic_period"`
	WeightProfileID  int64  `json:"weight_profile_id"`
	Seed             int64  `json:"seed"`
	RootVersionID    int64  `json:"root_version_id"`
}

type Version struct {
	ID                 int64     `json:"id"`
	ScenarioID         int64     `json:"scenario_id"`
	Kind               string    `json:"kind"`
	ParentID           *int64    `json:"parent_id,omitempty"`
	VUCDay             string    `json:"vuc_day,omitempty"`
	Layer              string    `json:"layer,omitempty"`
	ScheduleID         *int64    `json:"schedule_id,omitempty"`
	VUCVersionID       *int64    `json:"vuc_version_id,omitempty"`
	RemainingLessonIDs []int64   `json:"remaining_lesson_ids,omitempty"`
	Warnings           []string  `json:"warnings,omitempty"`
	Complete           *bool     `json:"complete,omitempty"`
	ScenarioName       string    `json:"scenario_name,omitempty"`
	Approved           bool      `json:"approved,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	Author             string    `json:"author"`
	Placed             *int      `json:"placed,omitempty"`
	HardViolations     *int      `json:"hard_violations,omitempty"`
	SoftPenalty        *float64  `json:"soft_penalty,omitempty"`
}

type ForkInput struct {
	OwnerID    int64
	RequestID  string
	Name       string
	ScenarioID int64
	VersionID  int64
}

func Read(ctx context.Context, q *db.Queries, owner, id int64) (Scenario, error) {
	row, err := q.ReadScenario(ctx, db.ReadScenarioParams{OwnerID: owner, ID: id})
	return Scenario(row), err
}

func Versions(ctx context.Context, q *db.Queries, owner, id int64) ([]Version, error) {
	rows, err := q.ListScenarioVersions(ctx, db.ListScenarioVersionsParams{OwnerID: owner, ID: id})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, pgx.ErrNoRows
	}
	versions := make([]Version, len(rows))
	for i, v := range rows {
		versions[i] = Version{ID: v.ID, ScenarioID: v.ScenarioID, Kind: v.Kind, VUCDay: v.VucDay.String, Layer: v.Layer.String}
		if v.ParentID.Valid {
			parent := v.ParentID.Int64
			versions[i].ParentID = &parent
		}
		if v.ScheduleID.Valid {
			scheduleID := v.ScheduleID.Int64
			versions[i].ScheduleID = &scheduleID
		}
		if v.VucVersionID.Valid {
			vucID := v.VucVersionID.Int64
			versions[i].VUCVersionID = &vucID
		}
		if len(v.RemainingLessonIds) > 0 {
			if err := json.Unmarshal(v.RemainingLessonIds, &versions[i].RemainingLessonIDs); err != nil {
				return nil, err
			}
		}
		if len(v.Warnings) > 0 {
			if err := json.Unmarshal(v.Warnings, &versions[i].Warnings); err != nil {
				return nil, err
			}
		}
		complete := v.Complete
		versions[i].Complete = &complete
	}
	return versions, nil
}

// Tree returns the connected immutable scenario family. Parent IDs remain global
// so shared ancestors are not copied into descendant branches.
func Tree(ctx context.Context, st *store.Store, owner, id int64) ([]Version, error) {
	rows, err := st.Pool().Query(ctx, `WITH RECURSIVE branches(id) AS (
		SELECT id FROM planning_scenarios WHERE id=$1 AND owner_id=$2
		UNION
		SELECT CASE WHEN linked.id=branches.id THEN linked.branch_parent_scenario_id ELSE linked.id END
		FROM branches JOIN planning_scenarios linked
		  ON linked.id=branches.id OR linked.branch_parent_scenario_id=branches.id
		WHERE linked.owner_id=$2 AND linked.branch_parent_scenario_id IS NOT NULL
	)
	SELECT v.id,v.scenario_id,v.kind,v.parent_id,v.vuc_day,v.layer,v.schedule_id,v.vuc_version_id,
		v.remaining_lesson_ids,v.warnings,v.complete,s.name,(a.version_id IS NOT NULL),v.created_at,
		coalesce(nullif(u.display_name,''),u.login),j.placed,j.hard_violations,j.soft_penalty
	FROM branches b JOIN planning_versions v ON v.scenario_id=b.id
	JOIN planning_scenarios s ON s.id=v.scenario_id
	JOIN users u ON u.id=s.owner_id
	LEFT JOIN planning_approvals a ON a.scenario_id=v.scenario_id AND a.version_id=v.id
	LEFT JOIN LATERAL (SELECT placed,hard_violations,soft_penalty FROM schedule_jobs WHERE schedule_id=v.schedule_id ORDER BY created_at DESC,id DESC LIMIT 1) j ON true
	ORDER BY v.id`, id, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := make([]Version, 0)
	for rows.Next() {
		var v Version
		var parent, scheduleID, vucID pgtype.Int8
		var vucDay, layer pgtype.Text
		var remaining, warnings []byte
		var complete pgtype.Bool
		var placed, hardViolations pgtype.Int4
		var softPenalty pgtype.Float8
		if err := rows.Scan(&v.ID, &v.ScenarioID, &v.Kind, &parent, &vucDay, &layer, &scheduleID, &vucID,
			&remaining, &warnings, &complete, &v.ScenarioName, &v.Approved, &v.CreatedAt, &v.Author, &placed, &hardViolations, &softPenalty); err != nil {
			return nil, err
		}
		if parent.Valid {
			v.ParentID = &parent.Int64
		}
		if scheduleID.Valid {
			v.ScheduleID = &scheduleID.Int64
		}
		if vucID.Valid {
			v.VUCVersionID = &vucID.Int64
		}
		v.VUCDay, v.Layer = vucDay.String, layer.String
		if len(remaining) > 0 {
			if err := json.Unmarshal(remaining, &v.RemainingLessonIDs); err != nil {
				return nil, err
			}
		}
		if len(warnings) > 0 {
			if err := json.Unmarshal(warnings, &v.Warnings); err != nil {
				return nil, err
			}
		}
		if complete.Valid {
			value := complete.Bool
			v.Complete = &value
		}
		if placed.Valid {
			value := int(placed.Int32)
			v.Placed = &value
		}
		if hardViolations.Valid {
			value := int(hardViolations.Int32)
			v.HardViolations = &value
		}
		if softPenalty.Valid {
			value := softPenalty.Float64
			v.SoftPenalty = &value
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, pgx.ErrNoRows
	}
	return versions, nil
}

// Fork creates an independent scenario whose immutable root links to the selected
// version. Schedule assignments are shared by reference until a new result is saved.
func Fork(ctx context.Context, st *store.Store, actor store.Actor, in ForkInput) (Scenario, bool, error) {
	var out Scenario
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_scenario", Reason: "fork scenario from saved version"}, func(q *db.Queries, tx pgx.Tx, event *store.Change) error {
		var sourceName string
		if err := tx.QueryRow(ctx, `SELECT s.name
			FROM planning_scenarios s JOIN planning_versions v ON v.scenario_id=s.id
			WHERE s.id=$1 AND s.owner_id=$2 AND v.id=$3`, in.ScenarioID, in.OwnerID, in.VersionID).
			Scan(&sourceName); err != nil {
			return err
		}
		var scenarioID int64
		err := tx.QueryRow(ctx, `INSERT INTO planning_scenarios (owner_id,request_id,name,dataset_version_id,weight_profile_id,weights_snapshot,seed,branch_parent_scenario_id,branch_parent_version_id)
			SELECT $1,$2,$3,s.dataset_version_id,s.weight_profile_id,s.weights_snapshot,s.seed,$4,$5
			FROM planning_scenarios s WHERE s.id=$4 AND s.owner_id=$1
			ON CONFLICT (owner_id,request_id) DO NOTHING RETURNING id`, in.OwnerID, in.RequestID, in.Name, in.ScenarioID, in.VersionID).Scan(&scenarioID)
		replay := errors.Is(err, pgx.ErrNoRows)
		if replay {
			var existingSourceScenario, existingSourceVersion pgtype.Int8
			if err := tx.QueryRow(ctx, `SELECT id,branch_parent_scenario_id,branch_parent_version_id,name FROM planning_scenarios WHERE owner_id=$1 AND request_id=$2`, in.OwnerID, in.RequestID).
				Scan(&scenarioID, &existingSourceScenario, &existingSourceVersion, &sourceName); err != nil {
				return err
			}
			if !existingSourceScenario.Valid || !existingSourceVersion.Valid || existingSourceScenario.Int64 != in.ScenarioID || existingSourceVersion.Int64 != in.VersionID || sourceName != in.Name {
				return ErrRequestConflict
			}
		} else if err != nil {
			return err
		}
		if !replay {
			var rootID int64
			var currentLayer string
			var parentSchedule pgtype.Int8
			var day pgtype.Text
			if err := tx.QueryRow(ctx, `SELECT COALESCE(v.layer,'full_time'),v.schedule_id,COALESCE(v.vuc_day,choice.vuc_day)
				FROM planning_versions v LEFT JOIN planning_versions choice ON choice.id=v.vuc_version_id
				WHERE v.id=$1 AND v.scenario_id=$2`, in.VersionID, in.ScenarioID).
				Scan(&currentLayer, &parentSchedule, &day); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO planning_versions (scenario_id,parent_id,kind,vuc_day,schedule_id)
				VALUES ($1,$2,'root',$3,$4) RETURNING id`, scenarioID, in.VersionID, day, parentSchedule).Scan(&rootID); err != nil {
				return err
			}
			var vucID pgtype.Int8
			if day.Valid {
				vucID = pgtype.Int8{Int64: rootID, Valid: true}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO planning_layer_state (scenario_id,current_layer,parent_schedule_id,vuc_version_id,current_version_id) VALUES ($1,$2,$3,$4,$5)`, scenarioID, currentLayer, parentSchedule, vucID, rootID); err != nil {
				return err
			}
			event.EntityID = strconv.FormatInt(scenarioID, 10)
			event.After = map[string]any{"branch_parent_scenario_id": in.ScenarioID, "branch_parent_version_id": in.VersionID, "root_version_id": rootID}
		}
		var readErr error
		out, readErr = Read(ctx, q, in.OwnerID, scenarioID)
		if readErr != nil {
			return readErr
		}
		if replay {
			return errForkReplay
		}
		return nil
	})
	if errors.Is(err, errForkReplay) {
		return out, false, nil
	}
	return out, err == nil, err
}

// Rename updates scenario metadata and writes its audit record atomically.
func Rename(ctx context.Context, st *store.Store, actor store.Actor, owner, id int64, name string) (Scenario, error) {
	var out Scenario
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_scenario", EntityID: strconv.FormatInt(id, 10), Reason: "rename scenario"}, func(q *db.Queries, tx pgx.Tx, event *store.Change) error {
		var before string
		if err := tx.QueryRow(ctx, `SELECT name FROM planning_scenarios WHERE id=$1 AND owner_id=$2 FOR UPDATE`, id, owner).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE planning_scenarios SET name=$3 WHERE id=$1 AND owner_id=$2`, id, owner, name); err != nil {
			return err
		}
		updated, readErr := Read(ctx, q, owner, id)
		if readErr != nil {
			return readErr
		}
		out = updated
		event.Before, event.After = map[string]string{"name": before}, map[string]string{"name": name}
		return nil
	})
	return out, err
}

// Approve appends an immutable approval for a complete saved version. Existing
// versions and their schedules are already immutable; the marker prevents the
// approval action itself from being silently replaced or removed.
func Approve(ctx context.Context, st *store.Store, actor store.Actor, owner, scenarioID, versionID int64) error {
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_approval", Reason: "approve complete scenario version"}, func(_ *db.Queries, tx pgx.Tx, event *store.Change) error {
		var ownedScenario int64
		if err := tx.QueryRow(ctx, `SELECT id FROM planning_scenarios WHERE id=$1 AND owner_id=$2 FOR UPDATE`, scenarioID, owner).Scan(&ownedScenario); err != nil {
			return err
		}
		var complete bool
		if err := tx.QueryRow(ctx, `SELECT v.complete FROM planning_versions v JOIN planning_scenarios s ON s.id=v.scenario_id
			WHERE s.id=$1 AND v.id=$2 FOR SHARE OF v`, scenarioID, versionID).Scan(&complete); err != nil {
			return err
		}
		if !complete {
			return ErrIncompleteVersion
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM planning_approvals WHERE scenario_id=$1 AND version_id=$2)`, scenarioID, versionID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return errApprovalReplay
		}
		if _, err := tx.Exec(ctx, `INSERT INTO planning_approvals (scenario_id,version_id,approved_by) VALUES ($1,$2,$3)`, scenarioID, versionID, owner); err != nil {
			return err
		}
		event.EntityID = strconv.FormatInt(scenarioID, 10) + ":" + strconv.FormatInt(versionID, 10)
		event.After = map[string]int64{"scenario_id": scenarioID, "version_id": versionID}
		return nil
	})
	if errors.Is(err, errApprovalReplay) {
		return nil
	}
	return err
}

// SelectVUCDay adds an immutable choice version that always branches from the scenario root.
func SelectVUCDay(ctx context.Context, st *store.Store, actor store.Actor, owner, scenarioID, rootVersionID int64, day string) (Version, error) {
	var version Version
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_version", Reason: "select VUC day from scenario root"}, func(q *db.Queries, tx pgx.Tx, event *store.Change) error {
		var active *string
		var revision int64
		if err := tx.QueryRow(ctx, `SELECT active_job_id,revision FROM planning_layer_state WHERE scenario_id=$1 FOR UPDATE`, scenarioID).Scan(&active, &revision); err != nil {
			return err
		}
		if active != nil {
			return errors.New("cannot change VUC day while a generation job is active")
		}
		var hasDraft bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM planning_drafts WHERE scenario_id=$1)`, scenarioID).Scan(&hasDraft); err != nil {
			return err
		}
		if hasDraft {
			return errors.New("commit or reject the open draft before changing the VUC day")
		}
		row, err := q.CreateScenarioVUCDayVersion(ctx, db.CreateScenarioVUCDayVersionParams{
			OwnerID: owner, ScenarioID: scenarioID, ParentVersionID: rootVersionID, VucDay: day,
		})
		if err != nil {
			return err
		}
		claimed, err := tx.Exec(ctx, `UPDATE planning_layer_state SET vuc_version_id=$2,current_version_id=$2,current_layer='full_time',parent_schedule_id=NULL,active_job_id=NULL,revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND active_job_id IS NULL AND revision=$3`, scenarioID, row.ID, revision)
		if err != nil {
			return err
		}
		if claimed.RowsAffected() != 1 {
			return errors.New("cannot change VUC day while a generation job is active")
		}
		version = Version{ID: row.ID, ScenarioID: row.ScenarioID, Kind: row.Kind, VUCDay: row.VucDay.String}
		if row.ParentID.Valid {
			parent := row.ParentID.Int64
			version.ParentID = &parent
		}
		event.EntityID = strconv.FormatInt(row.ID, 10)
		event.After = map[string]any{"scenario_id": scenarioID, "parent_version_id": rootVersionID, "vuc_day": day}
		return nil
	})
	return version, err
}

// Create serializes retries on the owner/request unique key. A replay rolls
// back the no-op transaction so a retry cannot add a second audit event.
func Create(ctx context.Context, st *store.Store, actor store.Actor, in db.InsertScenarioParams) (Scenario, bool, error) {
	var out Scenario
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_scenario", Reason: "create scenario and root"}, func(q *db.Queries, tx pgx.Tx, event *store.Change) error {
		id, err := q.InsertScenario(ctx, in)
		replay := errors.Is(err, pgx.ErrNoRows)
		if replay {
			id, err = q.GetScenarioByRequest(ctx, db.GetScenarioByRequestParams{OwnerID: in.OwnerID, RequestID: in.RequestID})
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if _, err = q.CreateScenarioRoot(ctx, id); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO planning_layer_state (scenario_id,current_version_id) VALUES ($1,(SELECT id FROM planning_versions WHERE scenario_id=$1 AND kind='root'))`, id); err != nil {
				return err
			}
		}
		out, err = Read(ctx, q, in.OwnerID, id)
		if err != nil {
			return err
		}
		if replay {
			if in.Name != out.Name || in.DatasetVersionID != out.DatasetVersionID || in.WeightProfileID != out.WeightProfileID || in.Seed != out.Seed {
				return ErrRequestConflict
			}
			return errReplay
		}
		event.EntityID = strconv.FormatInt(id, 10)
		event.After = map[string]int64{"dataset_version_id": out.DatasetVersionID, "root_version_id": out.RootVersionID}
		return nil
	})
	if errors.Is(err, errReplay) {
		return out, false, nil
	}
	return out, err == nil, err
}
