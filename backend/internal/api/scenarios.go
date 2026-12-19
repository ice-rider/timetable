package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type scenarioInput struct {
	RequestID        string `json:"request_id"`
	Name             string `json:"name"`
	DatasetVersionID int64  `json:"dataset_version_id"`
	WeightProfileID  int64  `json:"weight_profile_id"`
	Seed             *int64 `json:"seed"`
}

type vucDayVersionInput struct {
	ParentVersionID int64  `json:"parent_version_id"`
	Day             string `json:"day"`
}

type advanceLayerInput struct {
	Revision                 int64  `json:"revision"`
	ExpectedParentScheduleID *int64 `json:"expected_parent_schedule_id,omitempty"`
}

type forkScenarioInput struct {
	RequestID string `json:"request_id"`
	Name      string `json:"name"`
	VersionID int64  `json:"version_id"`
}

type renameScenarioInput struct {
	Name string `json:"name"`
}

func (in *advanceLayerInput) validate() error {
	var v validator
	v.between("revision", in.Revision, 0, 1<<53-1)
	if in.ExpectedParentScheduleID != nil {
		v.positive("expected_parent_schedule_id", *in.ExpectedParentScheduleID)
	}
	return v.err()
}

func (in *forkScenarioInput) validate() error {
	var v validator
	v.text("request_id", &in.RequestID, 1, 120)
	v.text("name", &in.Name, 1, 120)
	v.positive("version_id", in.VersionID)
	return v.err()
}

func (in *renameScenarioInput) validate() error {
	var v validator
	v.text("name", &in.Name, 1, 120)
	return v.err()
}

func (in vucDayVersionInput) validate() error {
	var v validator
	v.positive("parent_version_id", in.ParentVersionID)
	if in.Day != "MO" && in.Day != "TH" {
		v.addf("day", "must be MO or TH")
	}
	return v.err()
}

func (in *scenarioInput) validate() error {
	var v validator
	v.text("request_id", &in.RequestID, 1, 120)
	v.text("name", &in.Name, 1, 120)
	v.positive("dataset_version_id", in.DatasetVersionID)
	v.positive("weight_profile_id", in.WeightProfileID)
	if in.Seed == nil {
		v.addf("seed", "required")
	} else {
		v.between("seed", *in.Seed, 0, 1<<53-1)
	}
	return v.err()
}

func (s *server) registerScenarios() {
	admin := func(pattern string, h http.HandlerFunc) {
		s.handle(pattern, auth.Require(auth.RoleAdmin)(s.withStore(h)))
	}
	admin("POST /api/scenarios", s.createScenario)
	admin("GET /api/scenarios/{id}", s.readScenario(false))
	admin("GET /api/scenarios/{id}/versions", s.readScenario(true))
	admin("GET /api/scenarios/{id}/history", s.readScenarioHistory)
	admin("GET /api/scenarios/{id}/comparison", s.compareScenarioVersions)
	admin("POST /api/scenarios/{id}/branches", s.forkScenario)
	admin("PUT /api/scenarios/{id}/name", s.renameScenario)
	admin("POST /api/scenarios/{id}/versions/{version_id}/approve", s.approveScenarioVersion)
	admin("POST /api/scenarios/{id}/versions/{version_id}/restore", s.restoreScenarioVersion)
	admin("POST /api/scenarios/{id}/vuc-day-versions", s.createVUCDayVersion)
	admin("GET /api/scenarios/{id}/draft", s.getScenarioDraft)
	admin("POST /api/scenarios/{id}/draft/reject", s.postScenarioDraftReject)
	admin("GET /api/scenarios/{id}/layers", s.readScenarioLayers)
	admin("POST /api/scenarios/{id}/layers/advance", s.advanceScenarioLayer)
}

func (s *server) readScenarioHistory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	p, _ := auth.FromContext(r.Context())
	versions, err := planning.Tree(r.Context(), s.store, p.UserID, id)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario"), opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, versions)
}

func (s *server) forkScenario(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in forkScenarioInput
	if !s.decode(w, r, &in) {
		return
	}
	p, _ := auth.FromContext(r.Context())
	out, created, err := planning.Fork(r.Context(), s.store, p.Actor(), planning.ForkInput{OwnerID: p.UserID, RequestID: in.RequestID, Name: in.Name, ScenarioID: id, VersionID: in.VersionID})
	if errors.Is(err, planning.ErrRequestConflict) {
		httpx.WriteError(w, http.StatusConflict, "request_conflict", err.Error())
		return
	}
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario version"), opWrite)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
}

func (s *server) renameScenario(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in renameScenarioInput
	if !s.decode(w, r, &in) {
		return
	}
	p, _ := auth.FromContext(r.Context())
	out, err := planning.Rename(r.Context(), s.store, p.Actor(), p.UserID, id, in.Name)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario"), opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) approveScenarioVersion(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	versionID, err := pathID(r, "version_id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in struct {
		ConfirmSurplusHours *int `json:"confirm_surplus_hours,omitempty"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	p, _ := auth.FromContext(r.Context())
	if err := planning.Approve(r.Context(), s.store, p.Actor(), p.UserID, id, versionID, in.ConfirmSurplusHours); err != nil {
		if errors.Is(err, planning.ErrIncompleteVersion) {
			httpx.WriteError(w, http.StatusConflict, "version_incomplete", err.Error())
			return
		}
		if errors.Is(err, planning.ErrSurplusConfirmation) {
			httpx.WriteError(w, http.StatusConflict, "surplus_confirmation_required", err.Error())
			return
		}
		s.writeError(w, orNotFound(err, "scenario version"), opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"scenario_id": id, "version_id": versionID, "approved": true})
}

// advanceScenarioLayer waits for the current search's durable terminal state,
// then advances the scenario under a row lock. The caller's revision makes a
// repeated request idempotent across tabs.
func (s *server) advanceScenarioLayer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in advanceLayerInput
	if !s.decode(w, r, &in) {
		return
	}
	p, _ := auth.FromContext(r.Context())
	var active *string
	var currentLayer string
	var revision int64
	err = s.store.Pool().QueryRow(r.Context(), `SELECT st.active_job_id,st.current_layer,st.revision FROM planning_layer_state st JOIN planning_scenarios sc ON sc.id=st.scenario_id WHERE st.scenario_id=$1 AND sc.owner_id=$2`, id, p.UserID).Scan(&active, &currentLayer, &revision)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario"), opWrite)
		return
	}
	if revision != in.Revision {
		if p.Role == auth.RoleAIAgent {
			httpx.WriteError(w, http.StatusConflict, "run_state_changed", "Сценарий изменился. Получите текущие данные перед фиксацией.")
			return
		}
		s.readScenarioLayers(w, r)
		return
	}
	var scheduleID int64
	if p.Role == auth.RoleAIAgent && (active != nil || in.ExpectedParentScheduleID == nil) {
		httpx.WriteError(w, http.StatusConflict, "run_state_changed", "Сначала остановите расчёт, затем подтвердите ID его сохранённого результата.")
		return
	}
	if active != nil {
		// Ask the local worker to stop, then wait for its final schedule and job
		// status to commit. A timeout leaves the layer state untouched.
		if _, err := s.jobs.requestStop(r.Context(), *active, p.Actor()); err != nil {
			s.writeError(w, err, opWrite)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			var status string
			var saved pgtype.Int8
			if err := s.store.Pool().QueryRow(ctx, `SELECT status,schedule_id FROM schedule_jobs WHERE id=$1 AND scenario_id=$2`, *active, id).Scan(&status, &saved); err != nil {
				s.writeError(w, err, opWrite)
				return
			}
			if status == "completed" || status == "cancelled" || status == "failed" {
				if status == "failed" || !saved.Valid {
					httpx.WriteError(w, http.StatusConflict, "layer_result_missing", "current layer has no saved result to advance from")
					return
				}
				scheduleID = saved.Int64
				break
			}
			select {
			case <-ctx.Done():
				httpx.WriteError(w, http.StatusConflict, "generation_still_running", "generation did not stop before the advance deadline")
				return
			case <-ticker.C:
			}
		}
	} else {
		var saved pgtype.Int8
		err = s.store.Pool().QueryRow(r.Context(), `SELECT parent_schedule_id FROM planning_layer_state WHERE scenario_id=$1`, id).Scan(&saved)
		if err != nil {
			httpx.WriteError(w, http.StatusConflict, "layer_result_missing", "current layer has no saved result to advance from")
			return
		}
		if !saved.Valid {
			httpx.WriteError(w, http.StatusConflict, "layer_result_missing", "current layer has no saved result to advance from")
			return
		}
		scheduleID = saved.Int64
	}
	if in.ExpectedParentScheduleID != nil && *in.ExpectedParentScheduleID != scheduleID {
		httpx.WriteError(w, http.StatusConflict, "run_state_changed", "Сохранённый результат уже сменился.")
		return
	}
	var state struct {
		ScenarioID       int64       `json:"scenario_id"`
		CurrentLayer     string      `json:"current_layer"`
		ActiveJobID      *string     `json:"active_job_id,omitempty"`
		ParentScheduleID *int64      `json:"parent_schedule_id,omitempty"`
		VUCVersionID     *int64      `json:"vuc_version_id,omitempty"`
		CurrentVersionID int64       `json:"-"`
		StoredScheduleID pgtype.Int8 `json:"-"`
		Revision         int64       `json:"revision"`
	}
	err = s.store.InTx(r.Context(), func(q *db.Queries, tx pgx.Tx) error {
		var owner int64
		if err := tx.QueryRow(r.Context(), `SELECT st.current_layer,st.revision,sc.owner_id,st.vuc_version_id,st.active_job_id,st.parent_schedule_id,st.current_version_id FROM planning_layer_state st JOIN planning_scenarios sc ON sc.id=st.scenario_id WHERE st.scenario_id=$1 FOR UPDATE`, id).Scan(&state.CurrentLayer, &state.Revision, &owner, &state.VUCVersionID, &state.ActiveJobID, &state.StoredScheduleID, &state.CurrentVersionID); err != nil {
			return err
		}
		if owner != p.UserID {
			return pgx.ErrNoRows
		}
		if state.Revision != in.Revision {
			return nil
		}
		var hasDraft bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM planning_drafts WHERE scenario_id=$1)`, id).Scan(&hasDraft); err != nil {
			return err
		}
		if hasDraft {
			return &apiError{http.StatusConflict, "draft_open", "commit or reject the open manual draft before advancing the layer"}
		}
		if state.ActiveJobID != nil || !state.StoredScheduleID.Valid || state.StoredScheduleID.Int64 != scheduleID {
			return &apiError{http.StatusConflict, "layer_changed", "scenario layer changed while advance was pending"}
		}
		next := map[string]string{"full_time": "full_time_part_time", "full_time_part_time": "all_forms", "all_forms": "complete"}[state.CurrentLayer]
		if next == "" {
			return &apiError{http.StatusConflict, "layers_complete", "all generation layers are already complete"}
		}
		var resultJSON []byte
		var result generation.Result
		var resultJobID string
		if err := tx.QueryRow(r.Context(), `SELECT id,result FROM schedule_jobs WHERE scenario_id=$1 AND schedule_id=$2 AND layer=$3 ORDER BY updated_at DESC,id DESC LIMIT 1`, id, scheduleID, state.CurrentLayer).Scan(&resultJobID, &resultJSON); err == nil {
			if err := json.Unmarshal(resultJSON, &result); err != nil {
				return err
			}
		} else if errors.Is(err, pgx.ErrNoRows) {
			var remainingJSON, warningsJSON []byte
			var complete, restoredWrongLayer bool
			if err := tx.QueryRow(r.Context(), `SELECT remaining_lesson_ids,warnings,complete,
				kind='restore' AND layer IS DISTINCT FROM $3
				FROM planning_versions WHERE id=$1 AND scenario_id=$2`, state.CurrentVersionID, id, state.CurrentLayer).
				Scan(&remainingJSON, &warningsJSON, &complete, &restoredWrongLayer); err != nil {
				return err
			}
			if restoredWrongLayer {
				return &apiError{http.StatusConflict, "layer_result_missing", "Сначала рассчитайте текущий слой на восстановленной основе."}
			}
			if err := json.Unmarshal(remainingJSON, &result.RemainingLessonIDs); err != nil {
				return err
			}
			if err := json.Unmarshal(warningsJSON, &result.Warnings); err != nil {
				return err
			}
			result.Ready = complete
		} else {
			return err
		}
		parentVersionID := state.CurrentVersionID
		remaining, err := json.Marshal(result.RemainingLessonIDs)
		if err != nil {
			return err
		}
		warnings, err := json.Marshal(result.Warnings)
		if err != nil {
			return err
		}
		complete := result.Ready && len(result.RemainingLessonIDs) == 0 && result.HardViolations == 0
		var layerVersionID int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO planning_versions (scenario_id,parent_id,kind,layer,schedule_id,vuc_version_id,remaining_lesson_ids,warnings,complete) VALUES ($1,$2,'layer',$3,$4,$5,$6,$7,$8) RETURNING id`, id, parentVersionID, state.CurrentLayer, scheduleID, state.VUCVersionID, remaining, warnings, complete).Scan(&layerVersionID); err != nil {
			return err
		}
		if tag, err := tx.Exec(r.Context(), `UPDATE planning_layer_state SET current_layer=$2,active_job_id=NULL,parent_schedule_id=CASE WHEN $3::bigint>0 THEN $3 ELSE parent_schedule_id END,current_version_id=$4,revision=revision+1,updated_at=now() WHERE scenario_id=$1 AND revision=$5 AND current_version_id=$6`, id, next, scheduleID, layerVersionID, state.Revision, parentVersionID); err != nil {
			return err
		} else if tag.RowsAffected() != 1 {
			return &apiError{http.StatusConflict, "layer_changed", "scenario layer changed while advance was pending"}
		}
		var beforeScheduleID *int64
		if err := tx.QueryRow(r.Context(), `SELECT schedule_id FROM planning_versions WHERE id=$1`, parentVersionID).Scan(&beforeScheduleID); err != nil {
			return err
		}
		event := store.RunEvent{Kind: "layer_advanced", JobID: resultJobID, ScenarioID: id, BeforeVersionID: parentVersionID, AfterVersionID: layerVersionID, AfterScheduleID: scheduleID,
			Details: map[string]any{"previous_layer": state.CurrentLayer, "next_layer": next, "complete": complete}}
		if beforeScheduleID != nil {
			event.BeforeScheduleID = *beforeScheduleID
		}
		if err := store.AppendRunEvent(r.Context(), tx, p.Actor(), event); err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `SELECT st.scenario_id,st.current_layer,st.active_job_id,st.parent_schedule_id,st.vuc_version_id,st.revision FROM planning_layer_state st WHERE st.scenario_id=$1`, id).Scan(&state.ScenarioID, &state.CurrentLayer, &state.ActiveJobID, &state.ParentScheduleID, &state.VUCVersionID, &state.Revision)
	})
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	// A concurrent request may have advanced the revision while this request
	// was waiting for the generation job. Return the authoritative state.
	if state.ScenarioID == 0 {
		s.readScenarioLayers(w, r)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, state)
}

func (s *server) readScenarioLayers(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	p, _ := auth.FromContext(r.Context())
	var out struct {
		ScenarioID       int64   `json:"scenario_id"`
		CurrentLayer     string  `json:"current_layer"`
		ActiveJobID      *string `json:"active_job_id,omitempty"`
		ResultJobID      *string `json:"result_job_id,omitempty"`
		ParentScheduleID *int64  `json:"parent_schedule_id,omitempty"`
		VUCVersionID     *int64  `json:"vuc_version_id,omitempty"`
		Revision         int64   `json:"revision"`
	}
	err = s.store.Pool().QueryRow(r.Context(), `SELECT st.scenario_id,st.current_layer,st.active_job_id,st.parent_schedule_id,st.vuc_version_id,st.revision,result.id
        FROM planning_layer_state st JOIN planning_scenarios sc ON sc.id=st.scenario_id
        LEFT JOIN LATERAL (
          SELECT j.id FROM schedule_jobs j
          WHERE j.scenario_id=st.scenario_id AND j.layer=st.current_layer AND j.schedule_id=st.parent_schedule_id
            AND j.status IN ('completed','cancelled')
          ORDER BY j.created_at DESC,j.id DESC LIMIT 1
        ) result ON true
        WHERE st.scenario_id=$1 AND sc.owner_id=$2`, id, p.UserID).Scan(&out.ScenarioID, &out.CurrentLayer, &out.ActiveJobID, &out.ParentScheduleID, &out.VUCVersionID, &out.Revision, &out.ResultJobID)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario"), opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) createVUCDayVersion(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in vucDayVersionInput
	if !s.decode(w, r, &in) {
		return
	}
	if err := in.validate(); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	p, _ := auth.FromContext(r.Context())
	out, err := planning.SelectVUCDay(r.Context(), s.store, p.Actor(), p.UserID, id, in.ParentVersionID, in.Day)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario root"), opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (s *server) createScenario(w http.ResponseWriter, r *http.Request) {
	var in scenarioInput
	if !s.decode(w, r, &in) {
		return
	}
	p, _ := auth.FromContext(r.Context())
	out, created, err := planning.Create(r.Context(), s.store, p.Actor(), db.InsertScenarioParams{
		OwnerID: p.UserID, RequestID: in.RequestID, Name: in.Name, DatasetVersionID: in.DatasetVersionID, WeightProfileID: in.WeightProfileID, Seed: *in.Seed,
	})
	if errors.Is(err, planning.ErrRequestConflict) {
		httpx.WriteError(w, http.StatusConflict, "request_conflict", err.Error())
		return
	}
	if errors.Is(err, store.ErrDatasetChanged) {
		httpx.WriteError(w, http.StatusConflict, "dataset_changed", "Используйте активный набор данных.")
		return
	}
	if err != nil {
		s.writeError(w, orNotFound(err, "weight profile"), opWrite)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
}
func (s *server) readScenario(versions bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r, "id")
		if err != nil {
			s.writeError(w, err, opRead)
			return
		}
		p, _ := auth.FromContext(r.Context())
		var out any
		if versions {
			out, err = planning.Versions(r.Context(), s.store.Queries, p.UserID, id)
		} else {
			out, err = planning.Read(r.Context(), s.store.Queries, p.UserID, id)
		}
		if err != nil {
			s.writeError(w, orNotFound(err, "scenario"), opRead)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}
