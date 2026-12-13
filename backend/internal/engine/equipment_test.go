package engine

import "testing"

func TestRequiredProjector(t *testing.T) {
	in := smallInput()
	in.Lessons[0].RequiredEquipment = []string{" Проектор "}
	other := in.Rooms[0]
	other.ID = 500
	other.Name = "Equipped"
	other.Equipment = []string{"проектор"}
	in.Rooms = append(in.Rooms, other)
	p, err := NewProblem(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Lessons[0].Rooms; len(got) != 1 || got[0] != 3 {
		t.Fatalf("expected only equipped room, got %v", got)
	}
}
