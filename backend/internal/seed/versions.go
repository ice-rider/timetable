package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

// ErrInvalidDataset indicates that the supplied dataset or its version metadata failed validation.
var ErrInvalidDataset = errors.New("invalid dataset")

const portableSource = "portable_dataset"

// StageVersion records a validated input without changing the workspace.
// The audit event contains identifiers, never the source document.
func StageVersion(ctx context.Context, st *store.Store, actor store.Actor, period string, source PortableDataset) (int64, error) {
	period = strings.TrimSpace(period)
	if period == "" {
		return 0, errors.New("academic period is required")
	}
	data, err := source.ToDataset()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidDataset, err)
	}
	payload, err := json.Marshal(source)
	if err != nil {
		return 0, err
	}
	var version int64
	_, err = st.WithAudit(ctx, actor, store.Change{Entity: "dataset_version", Reason: "stage validated dataset"}, func(q *db.Queries, _ pgx.Tx, event *store.Change) error {
		checked := make(map[string]bool)
		for i, item := range data.Items {
			if item.DepartmentKey == "" || checked[item.DepartmentKey] {
				continue
			}
			if _, err := q.GetDepartment(ctx, item.DepartmentKey); errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: curriculum_items[%d] references an unknown department_key", ErrInvalidDataset, i)
			} else if err != nil {
				return err
			}
			checked[item.DepartmentKey] = true
		}
		if err := q.EnsureAcademicPeriod(ctx, period); err != nil {
			return err
		}
		id, err := q.CreateDatasetVersion(ctx, period)
		if err != nil {
			return err
		}
		doc, err := q.CreateSourceDocumentVersion(ctx, db.CreateSourceDocumentVersionParams{Kind: portableSource, Payload: payload})
		if err != nil {
			return err
		}
		version = id
		event.EntityID = strconv.FormatInt(id, 10)
		return q.LinkDatasetDocument(ctx, db.LinkDatasetDocumentParams{DatasetVersionID: id, DocumentVersionID: doc, Kind: portableSource})
	})
	if err != nil {
		return 0, err
	}
	return version, nil
}

// ReadPortableVersion returns the immutable source document with its original keys and metadata.
func ReadPortableVersion(ctx context.Context, st *store.Store, version int64) (PortableDataset, error) {
	var source PortableDataset
	raw, err := st.GetDatasetDocument(ctx, db.GetDatasetDocumentParams{DatasetVersionID: version, Kind: portableSource})
	if err != nil {
		return source, err
	}
	err = json.Unmarshal(raw, &source)
	return source, err
}

// ReadVersion resolves local identifiers inside the requested version only.
func ReadVersion(ctx context.Context, st *store.Store, version int64) (*Dataset, error) {
	source, err := ReadPortableVersion(ctx, st, version)
	if err != nil {
		return nil, err
	}
	return source.ToDataset()
}
