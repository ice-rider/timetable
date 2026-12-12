package api

import (
	"errors"
	"net/http"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

const maxDatasetBody = 20 << 20

type datasetImportInput struct {
	AcademicPeriod string               `json:"academic_period"`
	ConfirmReplace bool                 `json:"confirm_replace"`
	Dataset        seed.PortableDataset `json:"dataset"`
}

func (s *server) registerDataset() {
	s.handle("GET /api/dataset/template", auth.Require(auth.RoleAdmin)(http.HandlerFunc(s.datasetTemplate)))
	s.handle("POST /api/dataset", auth.Require(auth.RoleAdmin)(
		s.withStore(http.HandlerFunc(s.importDataset)),
	))
}

func (s *server) datasetTemplate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Disposition", `attachment; filename="timetable-dataset.json"`)
	httpx.WriteJSON(w, http.StatusOK, seed.PortableFromDataset(seed.Build(), "Синтетический шаблон"))
}

func (s *server) importDataset(w http.ResponseWriter, r *http.Request) {
	if s.jobs.hasActive() {
		httpx.WriteError(w, http.StatusConflict, "generation_running", "stop active generation jobs before replacing timetable data")
		return
	}
	var in datasetImportInput
	if err := httpx.DecodeJSON(w, r, &in, maxDatasetBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !in.ConfirmReplace {
		httpx.WriteError(w, http.StatusBadRequest, "confirmation_required",
			"confirm_replace must be true to activate the new dataset")
		return
	}
	var v validator
	v.text("academic_period", &in.AcademicPeriod, 0, 120)
	if err := v.err(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	if in.AcademicPeriod == "" {
		in.AcademicPeriod = "Не указан"
	}
	principal, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := seed.StageVersion(r.Context(), s.store, principal.Actor(), in.AcademicPeriod, in.Dataset)
	if errors.Is(err, seed.ErrInvalidDataset) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	counts, err := seed.ActivateVersion(r.Context(), s.store, principal.Actor(), id)
	if errors.Is(err, seed.ErrRunningSearch) {
		httpx.WriteError(w, http.StatusConflict, "generation_running", "Остановите расчёт перед сменой набора.")
		return
	}
	if errors.Is(err, seed.ErrLinkedAccounts) {
		httpx.WriteError(w, http.StatusConflict, "account_links", "У учётных записей есть привязки к группам или преподавателям. Сначала сверьте привязки.")
		return
	}
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		seed.Counts
		DatasetVersionID int64 `json:"dataset_version_id"`
	}{counts, id})
}
