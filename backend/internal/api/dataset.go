package api

import (
	"errors"
	"net/http"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/physicaleducation"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/workload"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

const maxDatasetBody = 20 << 20

type datasetImportInput struct {
	AcademicPeriod           string               `json:"academic_period"`
	ConfirmReplace           bool                 `json:"confirm_replace"`
	ExpectedDatasetVersionID *int64               `json:"expected_dataset_version_id,omitempty"`
	Dataset                  seed.PortableDataset `json:"dataset"`
}

type workloadPreviewInput struct {
	Workbook  []byte                   `json:"workbook"`
	Base      seed.PortableDataset     `json:"base"`
	RoomTypes map[db.LessonKind]string `json:"room_types"`
}

func (s *server) registerDataset() {
	s.registerSourceImports()
	s.registerCourseTerms()
	s.handle("POST /api/dataset/ofp/preview", auth.Require(auth.RoleAdmin)(http.HandlerFunc(s.previewOFP)))
	s.handle("POST /api/dataset/workload/preview", auth.Require(auth.RoleAdmin)(
		s.withStore(http.HandlerFunc(s.previewWorkload)),
	))
	s.handle("GET /api/dataset/active-source", auth.Require(auth.RoleAdmin)(s.withStore(http.HandlerFunc(s.activeDatasetSource))))
	s.handle("GET /api/dataset/template", auth.Require(auth.RoleAdmin)(http.HandlerFunc(s.datasetTemplate)))
	s.handle("POST /api/dataset", auth.Require(auth.RoleAdmin)(
		s.withStore(http.HandlerFunc(s.importDataset)),
	))
}

func (s *server) datasetTemplate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Disposition", `attachment; filename="timetable-dataset.json"`)
	httpx.WriteJSON(w, http.StatusOK, seed.PortableFromDataset(seed.Build(), "Синтетический шаблон"))
}

// activeDatasetSource supplies a base for subsequent imports using original source keys.
func (s *server) activeDatasetSource(w http.ResponseWriter, r *http.Request) {
	impact, err := s.currentReplacementImpact(r)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if impact.ActiveDatasetVersionID == nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Нет активного импортированного набора.")
		return
	}
	id := *impact.ActiveDatasetVersionID
	dataset, err := seed.ReadPortableVersion(r.Context(), s.store, id)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	period, err := s.store.GetVersionPeriod(r.Context(), id)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"dataset": dataset, "dataset_version_id": id, "academic_period": period})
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
	if in.ExpectedDatasetVersionID != nil {
		v.positive("expected_dataset_version_id", *in.ExpectedDatasetVersionID)
	}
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
	counts, err := seed.ActivateVersionExpected(r.Context(), s.store, principal.Actor(), id, in.ExpectedDatasetVersionID)
	if errors.Is(err, store.ErrDatasetChanged) {
		httpx.WriteError(w, http.StatusConflict, "dataset_changed", "Активный набор изменился. Возьмите актуальную версию и повторите предпросмотр.")
		return
	}
	if errors.Is(err, seed.ErrRunningSearch) {
		httpx.WriteError(w, http.StatusConflict, "generation_running", "Остановите расчёт перед сменой набора.")
		return
	}
	if errors.Is(err, seed.ErrTeacherConstraints) {
		httpx.WriteError(w, http.StatusConflict, "teacher_reconciliation", "Нужно подтвердить сопоставление преподавателей с действующими ограничениями и кафедрами.")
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

// previewWorkload converts the workbook for review. Activation remains an explicit import.
func (s *server) previewWorkload(w http.ResponseWriter, r *http.Request) {
	var in workloadPreviewInput
	if err := httpx.DecodeJSON(w, r, &in, maxDatasetBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Invalid workload preview request.")
		return
	}
	if in.Base.Format != seed.PortableFormat || in.Base.Version != seed.PortableVersion ||
		in.Base.SemesterWeeks < 1 || in.Base.SemesterWeeks > 52 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Invalid base format or semester length.")
		return
	}
	roomTypes := make(map[string]bool)
	for _, roomType := range in.Base.RoomTypes {
		roomTypes[roomType.Code] = true
	}
	for _, kind := range []db.LessonKind{db.LessonKindLecture, db.LessonKindSeminar, db.LessonKindLab} {
		if !roomTypes[in.RoomTypes[kind]] || in.RoomTypes[kind] == "" {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Each lesson kind requires a room type from the base dataset.")
			return
		}
	}
	book, err := sheet.Read(in.Workbook)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Could not read the workload workbook.")
		return
	}
	aliases, err := s.store.ListDepartmentAliases(r.Context())
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	keys := make(map[string]string)
	for _, alias := range aliases {
		if !alias.Verified {
			continue
		}
		if _, exists := keys[alias.Normalized]; exists {
			keys[alias.Normalized] = ""
		} else {
			keys[alias.Normalized] = alias.DepartmentKey
		}
	}
	result, err := workload.Convert(book, in.Base, workload.Options{RoomTypes: in.RoomTypes, DepartmentKeys: keys})
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (s *server) previewOFP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workbook    []byte               `json:"workbook"`
		Dataset     seed.PortableDataset `json:"dataset"`
		Disciplines []string             `json:"disciplines"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxDatasetBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Invalid OFP preview request.")
		return
	}
	if len(in.Disciplines) == 0 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Select the ordinary OFP discipline keys.")
		return
	}
	known := make(map[string]bool)
	for _, d := range in.Dataset.Disciplines {
		known[d.Key] = true
	}
	for _, key := range in.Disciplines {
		if !known[key] {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Unknown discipline key.")
			return
		}
	}
	book, err := sheet.Read(in.Workbook)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Could not read the OFP workbook.")
		return
	}
	prefs, issues := physicaleducation.Parse(book)
	if len(prefs) == 0 && len(issues) == 0 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "No OFP timetable rows found.")
		return
	}
	dataset, unmatched := physicaleducation.Apply(in.Dataset, in.Disciplines, prefs)
	if _, err := dataset.ToDataset(); err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Dataset seed.PortableDataset      `json:"dataset"`
		Issues  []physicaleducation.Issue `json:"issues"`
	}{dataset, append(append([]physicaleducation.Issue{}, issues...), unmatched...)})
}
