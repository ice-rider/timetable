package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/reconciliation"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

type analysisInput struct {
	Source   string `json:"source"`
	Layer    string `json:"layer"`
	Previous *int64 `json:"previous_dataset_version_id"`
	Rows     []struct {
		Sheet     string  `json:"sheet"`
		Row       int     `json:"row"`
		Teacher   *string `json:"teacher"`
		Inherited bool    `json:"teacher_inherited"`
	} `json:"rows"`
}

func (in *analysisInput) validate() error {
	var v validator
	v.text("source", &in.Source, 1, 120)
	v.text("layer", &in.Layer, 1, 40)
	if in.Previous != nil {
		v.positive("previous_dataset_version_id", *in.Previous)
	}
	if in.Rows == nil {
		v.addf("rows", "required")
	}
	for i := range in.Rows {
		row := &in.Rows[i]
		v.text("sheet", &row.Sheet, 1, 120)
		v.positive("row", int64(row.Row))
		if row.Teacher == nil {
			v.addf("teacher", "required")
		}
	}
	return v.err()
}

type mappingInput struct {
	Mapping string `json:"mapping"`
}

func (in *mappingInput) validate() error {
	var v validator
	v.text("mapping", &in.Mapping, 1, 500)
	return v.err()
}

func (s *server) registerIssues() {
	for _, pattern := range []string{"GET /api/dataset-versions/{id}/issues", "POST /api/dataset-versions/{id}/issues", "PUT /api/dataset-versions/{id}/issues/{issueID}"} {
		s.handle(pattern, auth.Require(auth.RoleAdmin)(s.withStore(s.issues)))
	}
}

func (s *server) issues(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	ctx := r.Context()
	p, _ := auth.FromContext(ctx)
	var out reconciliation.Journal
	var change func(*db.Queries) error
	switch r.Method {
	case http.MethodPost:
		var in analysisInput
		if !s.decode(w, r, &in) {
			return
		}
		var prior int64
		if in.Previous != nil {
			prior = *in.Previous
		}
		rows := make([]reconciliation.TeacherRow, len(in.Rows))
		for i, row := range in.Rows {
			rows[i] = reconciliation.TeacherRow{Source: in.Source, Sheet: row.Sheet, Row: row.Row, Teacher: *row.Teacher, TeacherInherited: row.Inherited}
		}
		change = func(q *db.Queries) error {
			return reconciliation.Analyze(ctx, q, db.ArchiveIssuesParams{DatasetVersionID: id, Source: in.Source, Layer: in.Layer}, prior, rows)
		}
	case http.MethodPut:
		issueID, err := pathID(r, "issueID")
		if err != nil {
			s.writeError(w, err, opWrite)
			return
		}
		var in mappingInput
		if !s.decode(w, r, &in) {
			return
		}
		change = func(q *db.Queries) error {
			_, err := q.ResolveIssue(ctx, db.ResolveIssueParams{ID: issueID, DatasetVersionID: id, Mapping: in.Mapping, AuthorID: p.UserID})
			return err
		}
	}
	if change == nil {
		out, err = reconciliation.Read(ctx, s.store.Queries, id)
	} else {
		event := store.Change{Entity: "dataset_issues", EntityID: strconv.FormatInt(id, 10), Reason: r.Method + " dataset issues"}
		_, err = s.store.WithAudit(ctx, p.Actor(), event, func(q *db.Queries, _ pgx.Tx, e *store.Change) error {
			if _, err := q.LockIssueDataset(ctx, id); err != nil {
				return err
			}
			if err := change(q); err != nil {
				return err
			}
			result, err := reconciliation.Read(ctx, q, id)
			out = result
			e.After = map[string]int{"issues": len(out.Issues)}
			return err
		})
	}
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			err = errors.New("reconciliation failed")
		}
		s.writeError(w, orNotFound(err, "dataset or issue"), opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
