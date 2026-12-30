package domain

// LocationKind distinguishes exclusive rooms from venues without a room reservation.
type LocationKind string

// Location kinds distinguish classrooms, shared facilities, remote meetings and external activities.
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

// Valid reports whether the effective location is supported, including the legacy empty value.
func (k LocationKind) Valid() bool {
	switch k.Effective() {
	case PhysicalRoom, SharedFacility, Online, External:
		return true
	}
	return false
}
