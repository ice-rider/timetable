package api

import (
	"errors"
	"net/http"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/planning"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

type scenarioInput struct {
	RequestID        string `json:"request_id"`
	Name             string `json:"name"`
	DatasetVersionID int64  `json:"dataset_version_id"`
	WeightProfileID  int64  `json:"weight_profile_id"`
	Seed             *int64 `json:"seed"`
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
