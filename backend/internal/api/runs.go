package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/runs"
)

func (s *server) registerRuns() {
	admin := func(pattern string, h http.HandlerFunc) {
		s.handle(pattern, auth.Require(auth.RoleAdmin)(s.withStore(h)))
	}
	admin("GET /api/runs", s.listRuns)
	admin("GET /api/runs/{id}", s.getRun)
}

func (s *server) listRuns(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := runs.Filter{Before: query.Get("before")}
	if len(filter.Before) > 128 {
		s.writeError(w, badRequest("invalid before cursor"), opRead)
		return
	}
	if raw := query.Get("scenario_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			s.writeError(w, badRequest("invalid scenario_id"), opRead)
			return
		}
		filter.ScenarioID = id
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			s.writeError(w, badRequest("limit must be between 1 and 100"), opRead)
			return
		}
		filter.Limit = limit
	}
	page, err := runs.List(r.Context(), s.store, filter)
	if errors.Is(err, runs.ErrCursor) {
		s.writeError(w, badRequest("unknown before cursor for this scope"), opRead)
		return
	}
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	principal, _ := auth.FromContext(r.Context())
	for i := range page.Runs {
		page.Runs[i].CanManage = canManageRun(principal, page.Runs[i])
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (s *server) getRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		s.writeError(w, badRequest("invalid run id"), opRead)
		return
	}
	before := r.URL.Query().Get("events_before")
	if len(before) > 256 {
		s.writeError(w, badRequest("invalid events_before cursor"), opRead)
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("events_limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 500 {
			s.writeError(w, badRequest("events_limit must be between 1 and 500"), opRead)
			return
		}
		limit = value
	}
	detail, err := runs.DetailPage(r.Context(), s.store, id, before, limit)
	if errors.Is(err, runs.ErrCursor) {
		s.writeError(w, badRequest("invalid events_before cursor"), opRead)
		return
	}
	if err != nil {
		s.writeError(w, orNotFound(err, "run"), opRead)
		return
	}
	principal, _ := auth.FromContext(r.Context())
	detail.Run.CanManage = canManageRun(principal, detail.Run)
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func canManageRun(principal auth.Principal, run runs.Run) bool {
	return principal.UserID > 0 && run.Owner != nil && run.Owner.ID == strconv.FormatInt(principal.UserID, 10)
}
