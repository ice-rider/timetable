package store

import "testing"

func TestRoomSourceStatusUsesRoomImportNormalization(t *testing.T) {
	for _, value := range []string{"", "  ", "Эксплуатируется", " В эксплуатации ", "operational"} {
		if !roomSourceStatusAllowsScheduling(value) {
			t.Errorf("valid status %q rejected", value)
		}
	}
	for _, value := range []string{"unknown", "не используется", "Не эксплуатируется", "Ремонт", "непонятно"} {
		if roomSourceStatusAllowsScheduling(value) {
			t.Errorf("invalid status %q accepted", value)
		}
	}
}
