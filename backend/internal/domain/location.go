package domain

// LocationKind distinguishes exclusive rooms from venues without a room reservation.
type LocationKind string

const (
	PhysicalRoom   LocationKind = "physical_room"
	SharedFacility LocationKind = "shared_facility"
	Online         LocationKind = "online"
	External       LocationKind = "external"
)

// Effective keeps legacy lessons in physical rooms.
func (k LocationKind) Effective() LocationKind {
	if k == "" {
		return PhysicalRoom
	}
	return k
}
func (k LocationKind) Valid() bool {
	switch k.Effective() {
	case PhysicalRoom, SharedFacility, Online, External:
		return true
	}
	return false
}
