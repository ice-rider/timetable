package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/generation"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

const maxPinnedPreviewsPerJob = 16

// previewRevision identifies the actual timetable shown, not the current step
// count or a JSON representation of the surrounding job.
func previewRevision(preview *generation.Preview) string {
	if preview == nil {
		return ""
	}
	body, err := json.Marshal(preview)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func validPreviewRevision(revision string) bool {
	if len(revision) != 64 {
		return false
	}
	for _, c := range revision {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

type pinnedPreview struct {
	VersionID    int64           `json:"version_id"`
	JobID        string          `json:"job_id"`
	BestRevision string          `json:"best_revision"`
	Preview      json.RawMessage `json:"preview"`
}

func (s *server) pinScheduleJobPreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		BestRevision string `json:"best_revision"`
	}
	if !validJobID(id) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid job id")
		return
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !validPreviewRevision(in.BestRevision) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid best revision")
		return
	}
	ctx := r.Context()
	principal, _ := auth.FromContext(ctx)
	out := pinnedPreview{JobID: id, BestRevision: in.BestRevision}
	err := s.store.InTx(ctx, func(_ *db.Queries, tx pgx.Tx) error {
		// Serialize snapshot creation and advance on the same scenario state.
		// Lock only state; a running solver can keep updating the current preview.
		var scenarioID, parentVersionID int64
		var vucID *int64
		var jobLayer, currentLayer string
		if err := tx.QueryRow(ctx, `SELECT j.scenario_id,st.current_version_id,st.vuc_version_id,j.layer,st.current_layer
            FROM schedule_jobs j JOIN planning_layer_state st ON st.scenario_id=j.scenario_id
            JOIN planning_scenarios sc ON sc.id=st.scenario_id
            WHERE j.id=$1 AND sc.owner_id=$2 FOR UPDATE OF st`, id, principal.UserID).
			Scan(&scenarioID, &parentVersionID, &vucID, &jobLayer, &currentLayer); err != nil {
			return err
		}
		// Check for a replay before checking latest, including after layer advance.
		err := tx.QueryRow(ctx, `SELECT version_id,preview FROM pinned_job_previews WHERE job_id=$1 AND best_revision=$2`, id, in.BestRevision).
			Scan(&out.VersionID, &out.Preview)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if jobLayer != currentLayer {
			return &apiError{http.StatusConflict, "preview_stale", "слой уже изменился; откройте нужную версию в истории"}
		}
		var activeJobID, latestJobID *string
		if err = tx.QueryRow(ctx, `SELECT st.active_job_id, (SELECT j.id FROM schedule_jobs j
            WHERE j.scenario_id=st.scenario_id AND j.layer=st.current_layer ORDER BY j.created_at DESC,j.id DESC LIMIT 1)
            FROM planning_layer_state st WHERE st.scenario_id=$1`, scenarioID).Scan(&activeJobID, &latestJobID); err != nil {
			return err
		}
		if (activeJobID != nil && *activeJobID != id) || (activeJobID == nil && (latestJobID == nil || *latestJobID != id)) {
			return &apiError{http.StatusConflict, "preview_stale", "есть более новая задача; откройте её предпросмотр"}
		}
		var raw []byte
		if err = tx.QueryRow(ctx, `SELECT preview FROM schedule_jobs WHERE id=$1`, id).Scan(&raw); err != nil {
			return err
		}
		var preview *generation.Preview
		if len(raw) != 0 {
			if err = json.Unmarshal(raw, &preview); err != nil {
				return err
			}
		}
		if previewRevision(preview) != in.BestRevision {
			return &apiError{http.StatusConflict, "preview_stale", "лучший вариант уже изменился; откройте обновлённый предпросмотр"}
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM pinned_job_previews WHERE job_id=$1`, id).Scan(&count); err != nil {
			return err
		}
		if count >= maxPinnedPreviewsPerJob {
			return &apiError{http.StatusConflict, "preview_limit", "лимит закреплённых предпросмотров для этой задачи исчерпан; сохранённые снимки доступны в истории"}
		}
		if err = tx.QueryRow(ctx, `INSERT INTO planning_versions (scenario_id,parent_id,kind,layer,vuc_version_id)
            VALUES ($1,$2,'preview',$3,$4) RETURNING id`, scenarioID, parentVersionID, jobLayer, vucID).Scan(&out.VersionID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO pinned_job_previews (job_id,best_revision,version_id,preview)
            VALUES ($1,$2,$3,$4) RETURNING preview`, id, in.BestRevision, out.VersionID, raw).Scan(&out.Preview); err != nil {
			return err
		}
		return store.AppendRunEvent(ctx, tx, principal.Actor(), store.RunEvent{
			Kind: "preview", JobID: id, ScenarioID: scenarioID, BeforeVersionID: parentVersionID, AfterVersionID: out.VersionID,
			Details: map[string]any{"preview_job_id": id, "best_revision": in.BestRevision},
		})
	})
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario preview"), opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) readPinnedScheduleJobPreview(w http.ResponseWriter, r *http.Request) {
	id, revision := r.PathValue("id"), r.PathValue("revision")
	if !validJobID(id) || !validPreviewRevision(revision) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid preview id")
		return
	}
	principal, _ := auth.FromContext(r.Context())
	out := pinnedPreview{JobID: id, BestRevision: revision}
	err := s.store.Pool().QueryRow(r.Context(), `SELECT pp.version_id,pp.preview
        FROM pinned_job_previews pp JOIN planning_versions v ON v.id=pp.version_id
        JOIN planning_scenarios sc ON sc.id=v.scenario_id
        WHERE pp.job_id=$1 AND pp.best_revision=$2 AND sc.owner_id=$3`, id, revision, principal.UserID).
		Scan(&out.VersionID, &out.Preview)
	if err != nil {
		s.writeError(w, orNotFound(err, "scenario preview"), opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
