package seed_test

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/storetest"
)

func TestStageDatasetVersions(t *testing.T) {
	st := storetest.New(t)
	ctx := t.Context()
	first := seed.Build()
	stage := func(d *seed.Dataset) int64 {
		id, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic", seed.PortableFromDataset(d, "fixture"))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := stage(first)
	second := seed.Build()
	second.Groups[0].Size++
	b := stage(second)
	if a == b {
		t.Fatal("version reused")
	}
	for id, src := range map[int64]*seed.Dataset{a: first, b: second} {
		got, err := seed.ReadVersion(ctx, st, id)
		if err != nil || got.Groups[0].Size != src.Groups[0].Size {
			t.Fatalf("version %d: %v", id, err)
		}
	}
	if _, err := st.Pool().Exec(ctx, "UPDATE source_document_versions SET payload='{}'"); err == nil {
		t.Fatal("accepted overwrite")
	}
	invalid := seed.PortableFromDataset(first, "bad")
	invalid.SemesterWeeks = 0
	if _, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic", invalid); err == nil {
		t.Fatal("accepted invalid input")
	}
	if _, err := st.GetTimeGrid(ctx); err == nil {
		t.Fatal("staging activated a dataset")
	}
	// Reject the link after both inserts, forcing the entire staging transaction to roll back.
	if _, err := st.Pool().Exec(ctx, "ALTER TABLE dataset_documents ADD CONSTRAINT reject_test_link CHECK (false) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.StageVersion(ctx, st, seed.Actor, "synthetic", seed.PortableFromDataset(first, "rollback")); err == nil {
		t.Fatal("expected transaction failure")
	}
	var docs int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM source_document_versions").Scan(&docs); err != nil || docs != 2 {
		t.Fatalf("document count=%d err=%v", docs, err)
	}
	var count int
	if err := st.Pool().QueryRow(ctx, "SELECT count(*) FROM dataset_versions").Scan(&count); err != nil || count != 2 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}
