package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

type draftMoveInput struct {
	draftTargetInput
	Revision int64         `json:"revision"`
	Changes  []edit.Change `json:"changes"`
}

type draftRevisionInput struct {
	draftTargetInput
	Revision int64 `json:"revision"`
}

// Older clients can still omit the pair; the UI always binds its write to its
// authenticated scenario and the same layer revision that was previewed.
type draftTargetInput struct {
	ScenarioID    *int64 `json:"scenario_id"`
	LayerRevision *int64 `json:"layer_revision"`
}

func (in draftTargetInput) validateTarget(v *validator) {
	switch {
	case in.ScenarioID != nil && in.LayerRevision != nil:
		v.positive("scenario_id", *in.ScenarioID)
		v.between("layer_revision", *in.LayerRevision, 0, 1<<53-1)
	case in.ScenarioID != nil || in.LayerRevision != nil:
		v.addf("scenario_id/layer_revision", "must be supplied together")
	}
}

func (in draftTargetInput) ctx(ctx context.Context) context.Context {
	if in.ScenarioID == nil || in.LayerRevision == nil {
		return ctx
	}
	return edit.WithDraftTarget(ctx, *in.ScenarioID, *in.LayerRevision)
}

func (in *draftRevisionInput) validate() error {
	var v validator
	v.between("revision", in.Revision, 0, 1<<53-1)
	in.validateTarget(&v)
	return v.err()
}

func (s *server) getScheduleDraft(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	draft, err := edit.New(s.store, nil, soft.DefaultWeights()).ReadDraft(r.Context(), p.UserID, id)
	if err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, draft)
}

func (s *server) getScenarioDraft(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	draft, err := edit.New(s.store, nil, soft.DefaultWeights()).ReadScenarioDraft(r.Context(), p.UserID, id)
	if err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, draft)
}

func (s *server) postScenarioDraftReject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in draftRevisionInput
	if !s.decode(w, r, &in) {
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := edit.New(s.store, nil, soft.DefaultWeights()).RejectScenarioDraft(r.Context(), p.UserID, id, in.Revision, p.Actor()); err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rejected": true})
}

func (s *server) postScheduleDraftMove(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in draftMoveInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		s.writeError(w, badRequest(err.Error()), opWrite)
		return
	}
	var v validator
	v.between("revision", in.Revision, 0, 1<<53-1)
	in.validateTarget(&v)
	v.between("changes count", int64(len(in.Changes)), 1, 64)
	for _, c := range in.Changes {
		v.positive("lesson_id", int64(c.Lesson))
		if !c.Unplace {
			v.between("period", int64(c.Slot.Period), 1, 16)
			if _, err := c.Slot.ToDomain(); err != nil {
				v.addf("slot", "invalid day or parity")
			}
		}
	}
	if err := v.err(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	row, err := s.store.GetSchedule(r.Context(), id)
	if err != nil {
		s.writeError(w, orNotFound(err, "schedule"), opWrite)
		return
	}
	draft, ev, err := edit.New(s.store, nil, weightsForSchedule(row)).MoveDraft(in.ctx(r.Context()), p.UserID, id, in.Revision, in.Changes, p.Actor())
	if err != nil {
		s.writeDraftError(w, err, &ev)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"draft": draft, "evaluation": ev})
}

func (s *server) postScheduleDraftUndo(w http.ResponseWriter, r *http.Request) {
	s.stepScheduleDraft(w, r, -1)
}
func (s *server) postScheduleDraftRedo(w http.ResponseWriter, r *http.Request) {
	s.stepScheduleDraft(w, r, 1)
}
func (s *server) stepScheduleDraft(w http.ResponseWriter, r *http.Request, direction int) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in draftRevisionInput
	if !s.decode(w, r, &in) {
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	service := edit.New(s.store, nil, soft.DefaultWeights())
	var draft edit.Draft
	if direction < 0 {
		draft, err = service.UndoDraft(in.ctx(r.Context()), p.UserID, id, in.Revision, p.Actor())
	} else {
		draft, err = service.RedoDraft(in.ctx(r.Context()), p.UserID, id, in.Revision, p.Actor())
	}
	if err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, draft)
}

func (s *server) postScheduleDraftReject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in draftRevisionInput
	if !s.decode(w, r, &in) {
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := edit.New(s.store, nil, soft.DefaultWeights()).RejectDraft(in.ctx(r.Context()), p.UserID, id, in.Revision, p.Actor()); err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rejected": true})
}

func (s *server) postScheduleDraftCommit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in draftRevisionInput
	if !s.decode(w, r, &in) {
		return
	}
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	versionID, scheduleID, err := edit.New(s.store, nil, soft.DefaultWeights()).CommitDraft(in.ctx(r.Context()), p.Actor(), p.UserID, id, in.Revision)
	if err != nil {
		s.writeDraftError(w, err, nil)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]int64{"version_id": versionID, "schedule_id": scheduleID})
}

func (s *server) writeDraftError(w http.ResponseWriter, err error, ev *edit.Evaluation) {
	switch {
	case errors.Is(err, edit.ErrDraftConflict), errors.Is(err, edit.ErrDraftStale), errors.Is(err, edit.ErrDraftNoUndo), errors.Is(err, edit.ErrDraftNoRedo), errors.Is(err, edit.ErrHardViolations):
		if ev != nil && errors.Is(err, edit.ErrHardViolations) {
			httpx.WriteJSON(w, http.StatusConflict, map[string]any{"error": "draft_conflict", "message": "move violates hard constraints", "evaluation": ev})
			return
		}
		httpx.WriteError(w, http.StatusConflict, "draft_conflict", err.Error())
	case errors.Is(err, edit.ErrDraftNotFound), errors.Is(err, edit.ErrScheduleNotFound):
		s.writeError(w, notFound("scenario draft"), opWrite)
	case errors.Is(err, store.ErrDatasetChanged):
		httpx.WriteError(w, http.StatusConflict, "dataset_changed", "The active data version changed; reload the scenario before editing.")
	case errors.Is(err, engine.ErrPinned):
		httpx.WriteError(w, http.StatusConflict, "schedule_conflict", "Занятие закреплено")
	case errors.Is(err, edit.ErrInvalidChange), errors.Is(err, edit.ErrUnknownLesson), errors.Is(err, edit.ErrUnknownRoom), errors.Is(err, engine.ErrSlotOutOfGrid), errors.Is(err, engine.ErrParityMismatch):
		s.writeError(w, unprocessable(err.Error()), opWrite)
	default:
		s.writeError(w, err, opWrite)
	}
}

func (s *server) postScheduleMove(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in struct {
		Changes []edit.Change `json:"changes"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		s.writeError(w, badRequest(err.Error()), opWrite)
		return
	}
	var v validator
	v.between("changes count", int64(len(in.Changes)), 1, 64)
	for _, c := range in.Changes {
		v.positive("lesson_id", int64(c.Lesson))
		if !c.Unplace {
			v.between("period", int64(c.Slot.Period), 1, 16)
			if _, err := c.Slot.ToDomain(); err != nil {
				v.addf("slot", "invalid day or parity")
			}
		}
	}
	if err := v.err(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	principal, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	row, err := s.store.GetSchedule(r.Context(), id)
	if err != nil {
		s.writeError(w, orNotFound(err, "schedule"), opRead)
		return
	}
	var scenarioManaged bool
	if err := s.store.Pool().QueryRow(r.Context(), `SELECT EXISTS(
		SELECT 1 FROM planning_versions WHERE schedule_id=$1
		UNION ALL SELECT 1 FROM schedule_jobs WHERE schedule_id=$1 AND scenario_id IS NOT NULL
	)`, id).Scan(&scenarioManaged); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	if scenarioManaged {
		httpx.WriteError(w, http.StatusConflict, "draft_required", "Scenario schedules are immutable; edit them through the branch draft.")
		return
	}
	ev, err := edit.New(s.store, nil, weightsForSchedule(row)).Commit(r.Context(), principal.Actor(), id, in.Changes, "manual relocation")
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, ev)
	case errors.Is(err, store.ErrArchived):
		httpx.WriteError(w, http.StatusConflict, "schedule_archived", "Архивное расписание доступно только для чтения.")
	case errors.Is(err, edit.ErrHardViolations):
		var reasons []string
		for _, violation := range ev.Violations {
			if violation.Strictness == "hard" && violation.Rule != "H7" {
				reasons = append(reasons, violation.Message)
			}
		}
		httpx.WriteError(w, http.StatusConflict, "schedule_conflict", strings.Join(reasons, "\n"))
	case errors.Is(err, edit.ErrScheduleNotFound):
		s.writeError(w, notFound("schedule"), opWrite)
	case errors.Is(err, engine.ErrPinned):
		httpx.WriteError(w, http.StatusConflict, "schedule_conflict", "Занятие закреплено")
	case errors.Is(err, edit.ErrInvalidChange), errors.Is(err, edit.ErrUnknownLesson), errors.Is(err, edit.ErrUnknownRoom),
		errors.Is(err, engine.ErrSlotOutOfGrid), errors.Is(err, engine.ErrParityMismatch):
		s.writeError(w, unprocessable(err.Error()), opWrite)
	default:
		s.writeError(w, err, opWrite)
	}
}
