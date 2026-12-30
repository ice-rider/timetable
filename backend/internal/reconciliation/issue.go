// Package reconciliation models import findings and deterministic teacher checks.
package reconciliation

import (
	"fmt"
	"strings"
)

// Issue codes identify teacher findings; severity and resolution state determine whether a layer remains blocked.
const (
	SeverityBlocking = "blocking"
	SeverityWarning  = "warning"

	StateOpen     = "open"
	StateResolved = "resolved"
	StateRecheck  = "recheck"

	CodeTeacherRequired  = "teacher_required"
	CodeTeacherInherited = "teacher_inherited"
)

// Issue identifies a finding in an imported source row and its dataset version.
type Issue struct {
	Source            string `json:"source"`
	Sheet             string `json:"sheet"`
	Row               int    `json:"row"`
	Field             string `json:"field"`
	Code              string `json:"code"`
	Severity          string `json:"severity"`
	Description       string `json:"description"`
	Suggestion        string `json:"suggestion"`
	State             string `json:"state"`
	Layer             string `json:"layer"`
	DocumentVersionID int64  `json:"document_version_id"`
	DatasetVersionID  int64  `json:"dataset_version_id"`
}

// TeacherRow is the provenance needed to validate a teacher assignment.
type TeacherRow struct {
	Source           string
	Sheet            string
	Row              int
	Discipline       string
	Teacher          string
	TeacherInherited bool
}

// Key returns the stable identity of an issue within a dataset version.
func Key(issue Issue) string {
	parts := []string{issue.Source, issue.Sheet, fmt.Sprint(issue.Row), issue.Field, issue.Code, issue.Layer}
	for i, part := range parts {
		parts[i] = fmt.Sprintf("%d:%s", len(part), part)
	}
	return strings.Join(parts, "|")
}

// AnalyzeTeachers reports missing and inherited teacher values. Previous issues
// should contain findings for the same source in the preceding dataset version.
func AnalyzeTeachers(
	rows []TeacherRow,
	documentVersionID, datasetVersionID int64,
	layer string,
	previous []Issue,
) []Issue {
	previousByKey := make(map[string]Issue, len(previous))
	for _, issue := range previous {
		previousByKey[Key(issue)] = issue
	}

	issues := make([]Issue, 0)
	for _, row := range rows {
		teacher := strings.TrimSpace(row.Teacher)
		if teacher == "" {
			issues = append(issues, Issue{
				Source: row.Source, Sheet: row.Sheet, Row: row.Row, Field: "teacher",
				Code: CodeTeacherRequired, Severity: SeverityBlocking,
				Description: "В строке не указан преподаватель.",
				Suggestion:  "Укажите преподавателя в исходной строке.", State: StateOpen,
				Layer: layer, DocumentVersionID: documentVersionID, DatasetVersionID: datasetVersionID,
			})
			continue
		}
		if row.TeacherInherited {
			issues = append(issues, Issue{
				Source: row.Source, Sheet: row.Sheet, Row: row.Row, Field: "teacher",
				Code: CodeTeacherInherited, Severity: SeverityWarning,
				Description: "Значение преподавателя унаследовано из предыдущей строки.",
				Suggestion:  "Проверьте, что строка продолжает тот же поток и дисциплину.", State: StateOpen,
				Layer: layer, DocumentVersionID: documentVersionID, DatasetVersionID: datasetVersionID,
			})
		}
	}
	unique := make([]Issue, 0, len(issues))
	seen := make(map[string]struct{}, len(issues))
	for _, issue := range issues {
		key := Key(issue)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, issue)
	}
	return preserveDecisions(unique, previousByKey)
}

func preserveDecisions(current []Issue, previous map[string]Issue) []Issue {
	for i := range current {
		old, ok := previous[Key(current[i])]
		if !ok {
			continue
		}
		if old.DocumentVersionID == current[i].DocumentVersionID {
			current[i].State = old.State
		} else if old.State == StateResolved || old.State == StateRecheck {
			current[i].State = StateRecheck
		}
	}
	return current
}

// BlocksLayer reports whether unresolved blocking findings prevent accepting a layer.
func BlocksLayer(issues []Issue, layer string) bool {
	for _, issue := range issues {
		if issue.Layer != layer || issue.Severity != SeverityBlocking {
			continue
		}
		if issue.State == StateOpen || issue.State == StateRecheck {
			return true
		}
	}
	return false
}
