package domain

// TeacherMode describes participation. Every member reserves the whole slot.
func TeacherMode(kind string, count int) string {
	if count <= 1 {
		return "single"
	}
	if kind == "lab" {
		return "reserved_all"
	}
	return "joint"
}
