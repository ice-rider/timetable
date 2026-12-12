package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

type issueDTO struct {
	ID                int64  `json:"id"`
	DatasetVersionID  int64  `json:"dataset_version_id"`
	DocumentVersionID int64  `json:"document_version_id"`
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
	Mapping           string `json:"mapping"`
	AuthorID          int64  `json:"author_id"`
}

type issueResultDTO struct {
	Issues        []issueDTO `json:"issues"`
	BlockedLayers []string   `json:"blocked_layers"`
}

// TestDatasetVersionIssueReconciliation exercises the authenticated issue workflow against
// synthetic source rows and immutable dataset versions created by importPortable.
func TestDatasetVersionIssueReconciliation(t *testing.T) {
	a := newTestAPI(t)
	firstSource := seed.PortableFromDataset(seed.Build(), "synthetic reconciliation source one")
	firstImport := importPortable(t, a, firstSource, "synthetic-reconciliation-period-one")
	path := fmt.Sprintf("/api/dataset-versions/%d/issues", firstImport.DatasetVersionID)
	analysis := issueAnalysisRequest()

	if r := a.call("", http.MethodGet, path, nil); r.code != http.StatusUnauthorized {
		t.Fatalf("anonymous issue read status = %d, want %d", r.code, http.StatusUnauthorized)
	}
	if r := a.call(a.student, http.MethodPost, path, analysis); r.code != http.StatusForbidden {
		t.Fatalf("student issue analysis status = %d, want %d", r.code, http.StatusForbidden)
	}

	first := analyzeIssues(t, a, firstImport.DatasetVersionID, analysis)
	missing := findIssue(t, first.Issues, "teacher_required", 7)
	inherited := findIssue(t, first.Issues, "teacher_inherited", 8)
	if missing.Severity != "blocking" || missing.State != "open" {
		t.Errorf("empty teacher issue is not open and blocking")
	}
	if inherited.Severity != "warning" || inherited.State != "open" {
		t.Errorf("inherited teacher issue is not an open warning")
	}
	if !containsString(first.BlockedLayers, "curriculum") {
		t.Errorf("unresolved blocking issue did not block the curriculum layer")
	}

	issuePath := fmt.Sprintf("%s/%d", path, missing.ID)
	resolved := updateIssueMapping(t, a, issuePath, "synthetic canonical teacher resolution")
	resolvedIssue := findIssue(t, resolved.Issues, "teacher_required", 7)
	if resolvedIssue.AuthorID <= 0 || resolvedIssue.ID != missing.ID || resolvedIssue.State != "resolved" {
		t.Errorf("mapping decision was not recorded on the blocking issue")
	}
	if containsString(resolved.BlockedLayers, "curriculum") {
		t.Errorf("resolved blocking issue still blocks the curriculum layer")
	}

	repeated := analyzeIssues(t, a, firstImport.DatasetVersionID, analysis)
	repeatedMissing := findIssue(t, repeated.Issues, "teacher_required", 7)
	if repeatedMissing.ID != missing.ID || repeatedMissing.State != "resolved" || repeatedMissing.Mapping != "synthetic canonical teacher resolution" {
		t.Errorf("repeated analysis did not preserve the saved mapping decision")
	}

	secondSource := firstSource
	secondSource.Name = "synthetic reconciliation source two"
	secondSource.Teachers = append([]seed.PortableTeacher(nil), firstSource.Teachers...)
	secondSource.Teachers[0].FullName += " changed"
	secondImport := importPortable(t, a, secondSource, "synthetic-reconciliation-period-two")
	if secondImport.DatasetVersionID == firstImport.DatasetVersionID {
		t.Fatal("new synthetic source did not create a new dataset version")
	}
	secondRequest := issueAnalysisRequest()
	secondRequest["previous_dataset_version_id"] = firstImport.DatasetVersionID
	second := analyzeIssues(t, a, secondImport.DatasetVersionID, secondRequest)
	recheck := findIssue(t, second.Issues, "teacher_required", 7)
	if recheck.Severity != "blocking" || recheck.State != "recheck" {
		t.Errorf("resolved issue from the previous document did not require recheck")
	}
	if recheck.DatasetVersionID != secondImport.DatasetVersionID || recheck.DocumentVersionID == missing.DocumentVersionID {
		t.Errorf("recheck issue does not reference the new dataset document")
	}
	if !containsString(second.BlockedLayers, "curriculum") {
		t.Errorf("blocking recheck issue did not block the new curriculum layer")
	}
	if newMissing := findIssue(t, second.Issues, "teacher_required", 7); newMissing.ID == missing.ID {
		t.Errorf("new document reused the previous issue ID")
	}

	// A finding ID is scoped to its dataset version and cannot be mapped through another version.
	crossVersionPath := fmt.Sprintf("/api/dataset-versions/%d/issues/%d", secondImport.DatasetVersionID, missing.ID)
	if r := a.do(http.MethodPut, crossVersionPath, map[string]string{"mapping": "synthetic cross-version attempt"}); r.code != http.StatusNotFound {
		t.Errorf("cross-version issue mapping status = %d, want %d", r.code, http.StatusNotFound)
	}
	oldAfter := getIssues(t, a, firstImport.DatasetVersionID)
	if old := findIssue(t, oldAfter.Issues, "teacher_required", 7); old.ID != missing.ID || old.State != "resolved" {
		t.Errorf("analyzing the new document changed the prior version's decision")
	}
	if r := a.call(a.student, http.MethodPut, issuePath, map[string]string{"mapping": "synthetic student attempt"}); r.code != http.StatusForbidden {
		t.Errorf("student issue mapping status = %d, want %d", r.code, http.StatusForbidden)
	}
}

func issueAnalysisRequest() map[string]any {
	return map[string]any{
		"source": "portable_dataset",
		"layer":  "curriculum",
		"rows": []any{
			map[string]any{"sheet": "Synthetic curriculum", "row": 7, "teacher": ""},
			map[string]any{"sheet": "Synthetic curriculum", "row": 8, "teacher": "Synthetic Teacher A", "teacher_inherited": true},
		},
	}
}

func analyzeIssues(t *testing.T, a *testAPI, datasetVersionID int64, body any) issueResultDTO {
	t.Helper()
	var result issueResultDTO
	a.must(http.StatusOK, http.MethodPost,
		fmt.Sprintf("/api/dataset-versions/%d/issues", datasetVersionID), body).decode(t, &result)
	return result
}

func updateIssueMapping(t *testing.T, a *testAPI, path, mapping string) issueResultDTO {
	t.Helper()
	var result issueResultDTO
	a.must(http.StatusOK, http.MethodPut, path, map[string]string{"mapping": mapping}).decode(t, &result)
	return result
}

func getIssues(t *testing.T, a *testAPI, datasetVersionID int64) issueResultDTO {
	t.Helper()
	var result issueResultDTO
	a.must(http.StatusOK, http.MethodGet,
		fmt.Sprintf("/api/dataset-versions/%d/issues", datasetVersionID), nil).decode(t, &result)
	return result
}

func findIssue(t *testing.T, issues []issueDTO, code string, row int) issueDTO {
	t.Helper()
	for _, issue := range issues {
		if issue.Code == code && issue.Row == row {
			return issue
		}
	}
	t.Fatalf("expected synthetic issue code %q on row %d", code, row)
	return issueDTO{}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
