package reconciliation

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// Entry pairs a stored finding with its resolution mapping and author, when available.
type Entry struct {
	Issue
	ID       int64  `json:"id"`
	Mapping  string `json:"mapping,omitempty"`
	AuthorID int64  `json:"author_id,omitempty"`
}

// Journal lists a dataset's current findings and the layers still blocked by them.
type Journal struct {
	Issues        []Entry  `json:"issues"`
	BlockedLayers []string `json:"blocked_layers"`
}

// Read builds the journal for a dataset version and returns its blocked layers in sorted order.
func Read(ctx context.Context, q *db.Queries, id int64) (Journal, error) {
	out := Journal{Issues: []Entry{}, BlockedLayers: []string{}}
	if _, err := q.IssueDataset(ctx, id); err != nil {
		return out, err
	}
	rows, err := q.CurrentIssues(ctx, id)
	if err != nil {
		return out, err
	}
	blocked := map[string]bool{}
	for _, row := range rows {
		e := Entry{ID: row.ID, Mapping: row.Mapping, AuthorID: row.AuthorID}
		if err := json.Unmarshal(row.Finding, &e.Issue); err != nil {
			return out, err
		}
		if e.AuthorID != 0 {
			e.State = StateResolved
		}
		if BlocksLayer([]Issue{e.Issue}, e.Layer) {
			blocked[e.Layer] = true
		}
		out.Issues = append(out.Issues, e)
	}
	for layer := range blocked {
		out.BlockedLayers = append(out.BlockedLayers, layer)
	}
	sort.Strings(out.BlockedLayers)
	return out, nil
}

// Analyze replaces one source/layer in a transaction holding the dataset lock.
// Decisions belong to one dataset only, even when documents are shared.
func Analyze(ctx context.Context, q *db.Queries, scope db.ArchiveIssuesParams, prior int64, rows []TeacherRow) error {
	id := scope.DatasetVersionID
	doc, err := q.IssueDocument(ctx, db.IssueDocumentParams{DatasetVersionID: id, Kind: scope.Source})
	if err != nil {
		return err
	}
	var previous []Issue
	if prior != 0 && prior != id {
		old, err := Read(ctx, q, prior)
		if err != nil {
			return err
		}
		for _, e := range old.Issues {
			if e.State == StateResolved {
				e.State = StateRecheck
			}
			previous = append(previous, e.Issue)
		}
	}
	current, err := Read(ctx, q, id)
	if err != nil {
		return err
	}
	for _, e := range current.Issues {
		previous = append(previous, e.Issue)
	}
	if err = q.ArchiveIssues(ctx, scope); err != nil {
		return err
	}
	for _, issue := range AnalyzeTeachers(rows, doc, id, scope.Layer, previous) {
		payload, err := json.Marshal(issue)
		if err != nil {
			return err
		}
		if err = q.SaveIssue(ctx, db.SaveIssueParams{DatasetVersionID: id, Source: scope.Source, Layer: scope.Layer, IssueKey: Key(issue), Finding: payload}); err != nil {
			return err
		}
	}
	return nil
}
