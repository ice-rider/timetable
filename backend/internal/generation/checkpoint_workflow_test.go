package generation

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/solver/stageb"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

func TestLayeredCheckpointBindsWorkflowContext(t *testing.T) {
	p := &engine.Problem{}
	opt := Options{
		JobID: "layered-job", Seed: 17, Parallelism: 1,
		Layer: engine.LayerFullTime, ScenarioID: 7, VUCVersionID: 11, ParentScheduleID: 13,
	}
	digest, err := inputDigest(p, nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	state := SearchState{
		Version:  searchVersion,
		Input:    digest,
		Seed:     opt.Seed,
		Workers:  []stageb.State{{Best: &stageb.Snapshot{Assignments: []engine.Assignment{}}}},
		Workflow: workflowContext(opt),
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip SearchState
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.Workflow != workflowContext(opt) {
		t.Fatalf("serialized workflow=%+v, want %+v", roundTrip.Workflow, workflowContext(opt))
	}

	service := &Service{}
	resume := opt
	resume.Restore = &roundTrip
	if err := service.prepareSearch(t.Context(), store.Actor{}, p, nil, &resume); err != nil {
		t.Fatalf("resume same workflow context: %v", err)
	}
	if resume.recorder.state.Workflow != workflowContext(opt) {
		t.Fatalf("restored workflow=%+v, want %+v", resume.recorder.state.Workflow, workflowContext(opt))
	}

	changed := opt
	changed.ParentScheduleID++
	changed.Restore = &roundTrip
	if err := service.prepareSearch(t.Context(), store.Actor{}, p, nil, &changed); !errors.Is(err, ErrIncompatibleSearch) {
		t.Fatalf("resume with changed parent schedule = %v, want ErrIncompatibleSearch", err)
	}

	legacy := roundTrip
	legacy.Workflow = WorkflowContext{}
	legacyResume := opt
	legacyResume.Restore = &legacy
	if err := service.prepareSearch(t.Context(), store.Actor{}, p, nil, &legacyResume); err != nil {
		t.Fatalf("resume digest-bound legacy context: %v", err)
	}
	if legacyResume.recorder.state.Workflow != workflowContext(opt) {
		t.Fatalf("upgraded legacy workflow=%+v, want %+v", legacyResume.recorder.state.Workflow, workflowContext(opt))
	}
}
