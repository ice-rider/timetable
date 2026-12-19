package api

import (
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/engine/soft"
)

func TestToSoftWeights(t *testing.T) {
	m := map[string]float64{"gaps": 10, "edge_slots": 1, "unknown": 99}
	w := toSoftWeights(m)
	if w[soft.Gaps] != 10 {
		t.Fatalf("gaps = %v", w[soft.Gaps])
	}
	if w[soft.EdgeSlots] != 1 {
		t.Fatalf("edge_slots = %v", w[soft.EdgeSlots])
	}
	if w[soft.BuildingTransitions] != soft.DefaultWeights()[soft.BuildingTransitions] {
		t.Fatalf("default leaked: %v", w[soft.BuildingTransitions])
	}
}

func TestWeightProfileInputValidate(t *testing.T) {
	cases := []struct {
		name string
		in   weightProfileInput
		ok   bool
	}{
		{"ok", weightProfileInput{Name: "p", Weights: map[string]float64{"gaps": 5}}, true},
		{"empty name", weightProfileInput{Name: "", Weights: map[string]float64{"gaps": 5}}, false},
		{"empty weights", weightProfileInput{Name: "p", Weights: map[string]float64{}}, false},
		{"unknown key", weightProfileInput{Name: "p", Weights: map[string]float64{"nope": 1}}, false},
		{"negative", weightProfileInput{Name: "p", Weights: map[string]float64{"gaps": -1}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.validate()
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, ok = %v", err, c.ok)
			}
		})
	}
}

func TestHistoricalWeightRetainsFractionalDefaultAndZero(t *testing.T) {
	for _, value := range []float64{0, 0.05, 0.25} {
		raw := map[string]float64{"historical_preferences": value}
		input := weightProfileInput{Name: "History", Weights: raw}
		if err := input.validate(); err != nil {
			t.Fatal(err)
		}
		if err := validateWeights(raw); err != nil {
			t.Fatal(err)
		}
		if got := normalizeWeightSnapshot(raw)["historical_preferences"]; got != value {
			t.Fatalf("normalize historical_preferences: got %g, want %g", got, value)
		}
		if got := toSoftWeights(raw)[soft.HistoricalPreferences]; got != value {
			t.Fatalf("profile historical_preferences: got %g, want %g", got, value)
		}
	}
	if err := validateWeights(map[string]float64{"gaps": 0.25}); err == nil {
		t.Fatal("non-historical criteria must still use integers")
	}
}
