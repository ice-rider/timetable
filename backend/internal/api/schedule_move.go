package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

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
