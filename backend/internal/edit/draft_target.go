package edit

import "context"

type draftTargetKey struct{}

// WithDraftTarget disambiguates branches which share an immutable schedule.
// Ownership and the revision are still checked inside the edit transaction.
func WithDraftTarget(ctx context.Context, scenarioID, layerRevision int64) context.Context {
	return context.WithValue(ctx, draftTargetKey{}, draftTarget{scenarioID: scenarioID, revision: layerRevision})
}

type draftTarget struct{ scenarioID, revision int64 }

func scopedDraft(ctx context.Context) draftTarget {
	claim, _ := ctx.Value(draftTargetKey{}).(draftTarget)
	return claim
}

func (d draftTarget) check(revision int64) error {
	if d.scenarioID > 0 && revision != d.revision {
		return ErrDraftConflict
	}
	return nil
}
