package store

import (
	"testing"

	roomingest "github.com/istu-pro-dev/timetable/backend/internal/ingest/rooms"
)

func TestRoomEligibilityRequiresExplicitOperationalStatusAndPositiveCapacity(t *testing.T) {
	for _, value := range []string{"Эксплуатируется", " В эксплуатации ", "operational"} {
		if !roomingest.IsSchedulable(value, 1) || roomingest.IsSchedulable(value, 0) {
			t.Errorf("eligibility did not require explicit positive capacity for %q", value)
		}
	}
	for _, value := range []string{"", "  ", "unknown", "не используется", "Не эксплуатируется", "Ремонт", "непонятно", "доступна", "исправна"} {
		if roomingest.IsSchedulable(value, 50) {
			t.Errorf("invalid status %q accepted", value)
		}
	}
}
