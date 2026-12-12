package seed

import (
	"context"
	"errors"
	"strconv"

	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrRunningSearch  = errors.New("generation in progress")
	ErrLinkedAccounts = errors.New("account links require reconciliation")
)

// ActivateVersion switches only the working projection. The immutable source,
// saved schedules, historical jobs and their checkpoints remain addressable.
func ActivateVersion(ctx context.Context, s *store.Store, actor store.Actor, id int64) (Counts, error) {
	data, err := ReadVersion(ctx, s, id)
	if err != nil {
		return Counts{}, err
	}
	event := store.Change{Entity: "dataset_version", EntityID: strconv.FormatInt(id, 10), Reason: "activate validated dataset", After: data.Counts()}
	_, err = s.WithAudit(ctx, actor, event, func(q *db.Queries, _ pgx.Tx, _ *store.Change) error {
		active, err := q.LockActiveDataset(ctx)
		if err != nil {
			return err
		}
		if active.Valid && active.Int64 == id {
			return nil
		}
		if busy, err := q.HasRunningSearch(ctx); err != nil {
			return err
		} else if busy {
			return ErrRunningSearch
		}
		if err = q.LockWorkingProjection(ctx); err != nil {
			return err
		}
		// Existing user FKs use ON DELETE SET NULL. Never detach an account or
		// infer its identity from a local key supplied by a different document.
		if linked, err := q.HasLinkedUsers(ctx); err != nil {
			return err
		} else if linked {
			return ErrLinkedAccounts
		}
		if err = store.ArchiveWorkingSet(ctx, q, active); err != nil {
			return err
		}
		for _, clear := range []func(context.Context) error{
			q.ClearActivePlacements, q.ClearActiveCurriculum, q.ClearActiveRooms, q.ClearActiveBuildings,
			q.ClearActiveRoomTypes, q.ClearActivePeriods, q.DeleteSeedGroups, q.DeleteSeedTeachers, q.DeleteSeedDisciplines,
		} {
			if err = clear(ctx); err != nil {
				return err
			}
		}
		if err = insert(ctx, q, data); err != nil {
			return err
		}
		if err = store.SnapshotActiveInput(ctx, q, id); err != nil {
			return err
		}
		return q.SetActiveDataset(ctx, pgtype.Int8{Int64: id, Valid: true})
	})
	if err != nil {
		return Counts{}, err
	}
	return data.Counts(), nil
}
