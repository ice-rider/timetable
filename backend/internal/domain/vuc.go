package domain

import "strings"

// IsVUCDiscipline identifies the documented curriculum title, allowing workbook whitespace and case variations.
func IsVUCDiscipline(name string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(name), " "), "Основы военной подготовки")
}
