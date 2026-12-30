package domain

import (
	"errors"
	"strings"
	"unicode"
)

// NormalizeStudyForm maps supported study-form labels to canonical keys and preserves an empty value.
func NormalizeStudyForm(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.NewReplacer("–", "-", "‑", "-", "—", "-", " ", "", ".", "").Replace(value)
	switch value {
	case "":
		return "", nil
	case "full_time", "очная", "очн", "очное":
		return "full_time", nil
	case "part_time", "очно-заочная", "очно-заочное", "очн-заочн", "очно-заочн", "очно-заочно", "очн-заочная":
		return "part_time", nil
	case "correspondence", "заочная", "заочн", "заочное":
		return "correspondence", nil
	}
	return "", errors.New("unknown study form")
}

// NormalizeEducationLevel maps supported qualification labels to canonical levels and preserves an empty value.
func NormalizeEducationLevel(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "bachelor", "бакалавриат", "бакалавр":
		return "bachelor", nil
	case "specialist", "специалитет", "специалист":
		return "specialist", nil
	case "master", "магистратура", "магистр":
		return "master", nil
	}
	return "", errors.New("unknown education level")
}

// EducationLevelHint is never persisted as a confirmed level.
func EducationLevelHint(code string) string {
	r := []rune(strings.ToUpper(strings.TrimSpace(code)))
	if len(r) < 4 || !unicode.IsDigit(r[1]) || !unicode.IsDigit(r[2]) || r[3] != '-' {
		return ""
	}
	switch r[0] {
	case 'Б':
		return "bachelor"
	case 'С':
		return "specialist"
	case 'М':
		return "master"
	}
	return ""
}
