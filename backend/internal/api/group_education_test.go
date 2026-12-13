package api

import (
	"fmt"
	"net/http"
	"testing"
)

type groupEducationResponse struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Course         int16  `json:"course"`
	Size           int32  `json:"size"`
	StudyForm      string `json:"study_form"`
	EducationLevel string `json:"education_level"`
	Program        string `json:"program"`
	Faculty        string `json:"faculty"`
	DepartmentKey  string `json:"department_key"`
	CalendarKey    string `json:"calendar_key"`
}

func TestGroupsEducationMetadataCRUD(t *testing.T) {
	a := newTestAPI(t)

	input := map[string]any{
		"name":            "SYN-EDU-01",
		"course":          0,
		"size":            22,
		"study_form":      "full_time",
		"education_level": "bachelor",
		"program":         "Synthetic program",
		"faculty":         "Synthetic faculty",
		"department_key":  "synthetic-department",
		"calendar_key":    "synthetic-calendar",
	}
	var created groupEducationResponse
	a.must(http.StatusCreated, http.MethodPost, "/api/groups", input).decode(t, &created)
	if created.Course != 0 || created.StudyForm != "full_time" || created.EducationLevel != "bachelor" ||
		created.Program != input["program"] || created.Faculty != input["faculty"] ||
		created.DepartmentKey != input["department_key"] || created.CalendarKey != input["calendar_key"] {
		t.Fatalf("created group metadata = %+v", created)
	}
	path := fmt.Sprintf("/api/groups/%d", created.ID)

	var fetched groupEducationResponse
	a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &fetched)
	if fetched != created {
		t.Fatalf("fetched group = %+v, want %+v", fetched, created)
	}

	input["name"] = "SYN-EDU-01-UPDATED"
	input["course"] = 6
	input["study_form"] = "correspondence"
	input["education_level"] = "master"
	var updated groupEducationResponse
	a.must(http.StatusOK, http.MethodPut, path, input).decode(t, &updated)
	if updated.Name != "SYN-EDU-01-UPDATED" || updated.Course != 6 || updated.StudyForm != "correspondence" || updated.EducationLevel != "master" {
		t.Fatalf("updated group = %+v", updated)
	}

	var listed []groupEducationResponse
	a.must(http.StatusOK, http.MethodGet, "/api/groups", nil).decode(t, &listed)
	if len(listed) != 1 || listed[0] != updated {
		t.Fatalf("group list = %+v, want one row %+v", listed, updated)
	}

	a.expectErr(http.StatusUnprocessableEntity, "validation_failed", http.MethodPost, "/api/groups", map[string]any{
		"name": "SYN-EDU-INVALID-COURSE", "course": 7,
	})

	a.must(http.StatusNoContent, http.MethodDelete, path, nil)
	a.expectErr(http.StatusNotFound, "not_found", http.MethodGet, path, nil)
}

func TestGroupEducationDefaultsAndStudyFormAliases(t *testing.T) {
	a := newTestAPI(t)
	for _, tc := range []struct {
		name      string
		studyForm string
		want      string
	}{
		{name: "omitted fields", want: ""},
		{name: "canonical part time", studyForm: "part_time", want: "part_time"},
		{name: "canonical full time", studyForm: "full_time", want: "full_time"},
		{name: "canonical correspondence", studyForm: "correspondence", want: "correspondence"},
		{name: "Russian очно-заочн alias", studyForm: "очно-заочн", want: "part_time"},
		{name: "Russian очно-заочно alias", studyForm: "очно-заочно", want: "part_time"},
		{name: "Russian очн-заочн alias", studyForm: "очн-заочн", want: "part_time"},
	} {
		body := map[string]any{"name": "SYN-FORM-" + tc.name}
		if tc.studyForm != "" {
			body["study_form"] = tc.studyForm
		}
		var created groupEducationResponse
		a.must(http.StatusCreated, http.MethodPost, "/api/groups", body).decode(t, &created)
		if created.Course != 1 {
			t.Errorf("course default = %d, want 1", created.Course)
		}
		if created.StudyForm != tc.want {
			t.Errorf("study_form = %q, want %q", created.StudyForm, tc.want)
		}
	}
}

func TestGroupEducationHintIsAdvisory(t *testing.T) {
	a := newTestAPI(t)
	input := map[string]any{"name": "Б99-SYN", "size": 20}
	var created group
	a.must(http.StatusCreated, http.MethodPost, "/api/groups", input).decode(t, &created)
	if created.EducationLevel != "" || created.EducationLevelHint != "bachelor" {
		t.Fatalf("unexpected inferred level: %+v", created)
	}
	input["education_level"] = "магистратура"
	var changed group
	a.must(http.StatusOK, http.MethodPut, fmt.Sprintf("/api/groups/%d", created.ID), input).decode(t, &changed)
	if changed.EducationLevel != "master" || changed.EducationLevelHint != "" {
		t.Fatalf("explicit level lost: %+v", changed)
	}
}
