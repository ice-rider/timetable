package api

import (
	"errors"
	"net/http"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

type restoreScenarioVersionInput struct {
	Revision *int64 `json:"revision"`
}

func (in *restoreScenarioVersionInput) validate() error {
	var v validator
	if in.Revision == nil {
		v.addf("revision", "required")
	} else {
		v.between("revision", *in.Revision, 0, 1<<53-1)
	}
	return v.err()
}

func (s *server) restoreScenarioVersion(w http.ResponseWriter, r *http.Request) {
	scenarioID, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	versionID, err := pathID(r, "version_id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in restoreScenarioVersionInput
	if !s.decode(w, r, &in) {
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	out, err := planning.RestoreVersion(r.Context(), s.store, p.Actor(), planning.RestoreInput{
		OwnerID: p.UserID, ScenarioID: scenarioID, SourceVersionID: versionID, ExpectedRevision: *in.Revision,
	})
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusCreated, out)
	case errors.Is(err, planning.ErrRestoreStale):
		httpx.WriteError(w, http.StatusConflict, "restore_stale", "Сценарий изменился. Обновите версии и повторно проверьте выбор.")
	case errors.Is(err, planning.ErrRestoreActiveJob):
		httpx.WriteError(w, http.StatusConflict, "restore_active_job", "Сначала остановите расчёт.")
	case errors.Is(err, planning.ErrRestoreOpenDraft):
		httpx.WriteError(w, http.StatusConflict, "restore_open_draft", "Сохраните или отклоните ручной черновик.")
	case errors.Is(err, planning.ErrRestoreNeedsFork):
		httpx.WriteError(w, http.StatusConflict, "restore_fork_required", "У версии другой слой или календарь. Для работы от неё создайте ответвление.")
	case errors.Is(err, planning.ErrRestoreUnsettled):
		httpx.WriteError(w, http.StatusConflict, "restore_unsettled", "Сначала зафиксируйте текущий результат слоя.")
	case errors.Is(err, planning.ErrRestoreNoSchedule):
		httpx.WriteError(w, http.StatusConflict, "restore_no_schedule", "У выбранного узла нет сохранённого расписания.")
	case errors.Is(err, planning.ErrRestoreCurrent):
		httpx.WriteError(w, http.StatusConflict, "restore_already_current", "Выбранная версия уже текущая.")
	case errors.Is(err, planning.ErrRestoreConflicts):
		httpx.WriteError(w, http.StatusConflict, "restore_conflicts", "Назначения старой версии несовместимы с текущими обязательными ограничениями.")
	case errors.Is(err, store.ErrDatasetChanged):
		httpx.WriteError(w, http.StatusConflict, "dataset_changed", "Архив нельзя восстановить поверх другого активного набора.")
	default:
		s.writeError(w, orNotFound(err, "owned scenario version"), opWrite)
	}
}

type evaluateScheduleDraftInput struct {
	ScenarioID    int64         `json:"scenario_id"`
	Revision      *int64        `json:"revision"`
	LayerRevision *int64        `json:"layer_revision"`
	Changes       []edit.Change `json:"changes"`
}

func (in *evaluateScheduleDraftInput) validate() error {
	var v validator
	v.positive("scenario_id", in.ScenarioID)
	for _, field := range []struct {
		name  string
		value *int64
	}{{"revision", in.Revision}, {"layer_revision", in.LayerRevision}} {
		if field.value == nil {
			v.addf(field.name, "required")
		} else {
			v.between(field.name, *field.value, 0, 1<<53-1)
		}
	}
	v.between("changes count", int64(len(in.Changes)), 1, 64)
	seen := map[int64]bool{}
	for _, c := range in.Changes {
		v.positive("lesson_id", int64(c.Lesson))
		if seen[int64(c.Lesson)] {
			v.addf("lesson_id", "duplicate")
		}
		seen[int64(c.Lesson)] = true
		if !c.Unplace {
			v.between("period", int64(c.Slot.Period), 1, 16)
			if _, err := c.Slot.ToDomain(); err != nil {
				v.addf("slot", "invalid day or parity")
			}
		}
	}
	return v.err()
}

func (s *server) evaluateScheduleDraft(w http.ResponseWriter, r *http.Request) {
	scheduleID, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	var in evaluateScheduleDraftInput
	if !s.decode(w, r, &in) {
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	out, err := edit.New(s.store, nil, soft.DefaultWeights()).EvaluateDraft(
		r.Context(), p.UserID, in.ScenarioID, scheduleID, *in.Revision, *in.LayerRevision, in.Changes,
	)
	if err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
