// Package constraints records scheduling rule semantics by snapshot version.
package constraints

type Kind string

const (
	Mandatory  Kind = "hard"
	Preference Kind = "heavy_soft"
	Diagnostic Kind = "diagnostic"

	Current = 1
)

type Rule struct {
	Code     string
	Kind     Kind
	Priority int
	Source   string
}

const (
	LessonOrder        = "lesson_order"
	LessonOrderPenalty = 20
)

func Catalog(version int) []Rule {
	order := Mandatory
	if version >= Current {
		order = Preference
	}
	return []Rule{
		{"H1", Mandatory, 100, "teacher occupancy"},
		{"H2", Mandatory, 100, "student occupancy"},
		{"H3", Mandatory, 100, "room occupancy"},
		{"H4", Mandatory, 100, "availability"},
		{"H5", Mandatory, 100, "room type and equipment"},
		{"H6", Mandatory, 100, "room capacity"},
		{"H7", Diagnostic, 0, "completeness"},
		{"H8", Mandatory, 100, "daily load"},
		{"semester_placement", Mandatory, 100, "calendar and fixed events"},
		{"student_daily_limit", Mandatory, 100, "student daily limits"},
		{LessonOrder, order, LessonOrderPenalty, "academic sequence"},
		{"part_time_days", Mandatory, 100, "confirmed part-time schedule"},
	}
}
