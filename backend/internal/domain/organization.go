package domain

import "strings"

// Faculty and Department use stable keys. Display names may change between
// dataset versions without changing identity.
type Faculty struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type Department struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	FacultyKey string `json:"faculty_key,omitempty"`
}

type DepartmentAlias struct {
	DepartmentKey string `json:"department_key"`
	Alias         string `json:"alias"`
	Normalized    string `json:"normalized"`
	Verified      bool   `json:"verified"`
}

type TeacherDepartment struct {
	TeacherID     TeacherID `json:"teacher_id"`
	DepartmentKey string    `json:"department_key"`
}

// NormalizeDepartmentAlias performs conservative matching. Punctuation and ё
// remain significant so similar names are never silently merged.
func NormalizeDepartmentAlias(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}
