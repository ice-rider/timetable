package planning

import (
	"context"
	"errors"
	"strconv"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

var ErrRequestConflict = errors.New("request_id already used with different parameters")
var errReplay = errors.New("scenario already created")

type Scenario struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	DatasetVersionID int64  `json:"dataset_version_id"`
	AcademicPeriod   string `json:"academic_period"`
	WeightProfileID  int64  `json:"weight_profile_id"`
	Seed             int64  `json:"seed"`
	RootVersionID    int64  `json:"root_version_id"`
}

type Version struct {
	ID         int64  `json:"id"`
	ScenarioID int64  `json:"scenario_id"`
	Kind       string `json:"kind"`
}

func Read(ctx context.Context, q *db.Queries, owner, id int64) (Scenario, error) {
	row, err := q.ReadScenario(ctx, db.ReadScenarioParams{OwnerID: owner, ID: id})
	return Scenario(row), err
}

func Versions(ctx context.Context, q *db.Queries, owner, id int64) ([]Version, error) {
	rows, err := q.ListScenarioVersions(ctx, db.ListScenarioVersionsParams{OwnerID: owner, ID: id})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, pgx.ErrNoRows
	}
	versions := make([]Version, len(rows))
	for i, v := range rows {
		versions[i] = Version(v)
	}
	return versions, nil
}

// Create serializes retries on the owner/request unique key. A replay rolls
// back the no-op transaction so a retry cannot add a second audit event.
func Create(ctx context.Context, st *store.Store, actor store.Actor, in db.InsertScenarioParams) (Scenario, bool, error) {
	var out Scenario
	_, err := st.WithAudit(ctx, actor, store.Change{Entity: "planning_scenario", Reason: "create scenario and root"}, func(q *db.Queries, _ pgx.Tx, event *store.Change) error {
		id, err := q.InsertScenario(ctx, in)
		replay := errors.Is(err, pgx.ErrNoRows)
		if replay {
			id, err = q.GetScenarioByRequest(ctx, db.GetScenarioByRequestParams{OwnerID: in.OwnerID, RequestID: in.RequestID})
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if _, err = q.CreateScenarioRoot(ctx, id); err != nil {
				return err
			}
		}
		out, err = Read(ctx, q, in.OwnerID, id)
		if err != nil {
			return err
		}
		if replay {
			if in.Name != out.Name || in.DatasetVersionID != out.DatasetVersionID || in.WeightProfileID != out.WeightProfileID || in.Seed != out.Seed {
				return ErrRequestConflict
			}
			return errReplay
		}
		event.EntityID = strconv.FormatInt(id, 10)
		event.After = map[string]int64{"dataset_version_id": out.DatasetVersionID, "root_version_id": out.RootVersionID}
		return nil
	})
	if errors.Is(err, errReplay) {
		return out, false, nil
	}
	return out, err == nil, err
}
