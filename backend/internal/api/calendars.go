package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/istu-pro-dev/timetable/backend/internal/calendar"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

func decodeGroupCalendar(row db.GroupCalendar) (calendar.GroupCalendar, error) {
	var c calendar.GroupCalendar
	if err := json.Unmarshal(row.Payload, &c); err != nil {
		return c, err
	}
	return c, nil
}

func (s *server) listGroupCalendars(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		rows, err := q.ListGroupCalendars(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]calendar.GroupCalendar, 0, len(rows))
		for _, row := range rows {
			c, err := decodeGroupCalendar(row)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, nil
	})
}

func (s *server) getGroupCalendar(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		row, err := q.GetGroupCalendar(ctx, key)
		if err != nil {
			return nil, orNotFound(err, "group calendar")
		}
		return decodeGroupCalendar(row)
	})
}

func (s *server) putGroupCalendar(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var in calendar.GroupCalendar
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		s.writeError(w, badRequest(err.Error()), opWrite)
		return
	}
	if key == "" || in.Key != key {
		s.writeError(w, unprocessable("calendar key must match the path"), opWrite)
		return
	}
	if err := in.Validate(); err != nil {
		s.writeError(w, unprocessable(err.Error()), opWrite)
		return
	}
	raw, err := json.Marshal(in)
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	s.mutate(w, r, mutation{entity: "group_calendar", entityID: key, op: opWrite, status: http.StatusOK,
		run: func(ctx context.Context, q *db.Queries, change *store.Change) (any, error) {
			row, err := q.GetGroupCalendar(ctx, key)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
			if err == nil {
				before, err := decodeGroupCalendar(row)
				if err != nil {
					return nil, err
				}
				change.Before = before
			}
			if err := q.UpsertGroupCalendar(ctx, db.UpsertGroupCalendarParams{Key: key, Payload: raw}); err != nil {
				return nil, err
			}
			change.After = in
			return in, nil
		},
	})
}
