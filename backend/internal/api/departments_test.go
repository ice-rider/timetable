package api

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
)

func TestDepartmentsAssignmentsAndVersionSnapshot(t *testing.T) {
	a := newTestAPI(t)
	a.must(http.StatusOK, http.MethodPut, "/api/faculties/syn-f", map[string]any{"name": "Faculty A"})
	a.must(http.StatusOK, http.MethodPut, "/api/departments/syn-a", map[string]any{"name": "Department A", "faculty_key": "syn-f"})
	a.must(http.StatusOK, http.MethodPut, "/api/departments/syn-b", map[string]any{"name": "Department B", "faculty_key": "syn-f"})
	var teacher teacher
	a.must(http.StatusCreated, http.MethodPost, "/api/teachers", map[string]any{"full_name": "Synthetic Teacher", "short_name": "S. Teacher"}).decode(t, &teacher)
	teacherPath := fmt.Sprintf("/api/teachers/%d/departments", teacher.ID)
	var departments []string
	a.must(http.StatusOK, http.MethodPut, teacherPath, map[string]any{"department_keys": []string{"syn-a", "syn-b"}}).decode(t, &departments)
	if len(departments) != 2 {
		t.Fatalf("teacher departments: %v", departments)
	}
	a.must(http.StatusOK, http.MethodGet, teacherPath, nil).decode(t, &departments)
	if len(departments) != 2 {
		t.Fatalf("stored teacher departments: %v", departments)
	}

	for _, key := range []string{"syn-a", "syn-b"} {
		a.must(http.StatusOK, http.MethodPut, "/api/department-aliases", map[string]any{"department_key": key, "alias": "Shared Name", "verified": true})
	}
	var resolution struct {
		Status         string `json:"status"`
		DepartmentKey  string `json:"department_key"`
		CandidateCount int    `json:"candidate_count"`
	}
	a.must(http.StatusOK, http.MethodGet, "/api/department-aliases?name=SHARED%20%20NAME", nil).decode(t, &resolution)
	if resolution.Status != "ambiguous" || resolution.DepartmentKey != "" || resolution.CandidateCount != 2 {
		t.Fatalf("ambiguous alias auto-resolved: %+v", resolution)
	}
	a.must(http.StatusOK, http.MethodPut, "/api/department-aliases", map[string]any{"department_key": "syn-a", "alias": "Unique Name", "verified": false})
	a.must(http.StatusOK, http.MethodGet, "/api/department-aliases?name=unique%20name", nil).decode(t, &resolution)
	if resolution.Status != "unresolved" {
		t.Fatalf("unverified alias resolved: %+v", resolution)
	}

	a.must(http.StatusOK, http.MethodPut, "/api/time-grid", map[string]any{"days": 6, "periods_per_day": 7})
	if err := a.st.EnsureAcademicPeriod(t.Context(), "synthetic"); err != nil {
		t.Fatal(err)
	}
	version, err := a.st.CreateDatasetVersion(t.Context(), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SnapshotActiveInput(t.Context(), a.st.Queries, version); err != nil {
		t.Fatal(err)
	}
	before, err := a.st.GetDatasetSnapshot(t.Context(), version)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(before, []byte("Department A")) || !bytes.Contains(before, []byte("syn-b")) {
		t.Fatal("snapshot omits organization assignments")
	}
	a.must(http.StatusOK, http.MethodPut, "/api/departments/syn-a", map[string]any{"name": "Renamed Department", "faculty_key": "syn-f"})
	a.must(http.StatusOK, http.MethodPut, teacherPath, map[string]any{"department_keys": []string{"syn-b"}})
	after, err := a.st.GetDatasetSnapshot(t.Context(), version)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("organization update changed an existing dataset version")
	}
}

func TestCurriculumDepartmentIsPerItem(t *testing.T) {
	a := newTestAPI(t)
	for _, key := range []string{"syn-a", "syn-b"} {
		a.must(http.StatusOK, http.MethodPut, "/api/departments/"+key, map[string]any{"name": key})
	}
	a.must(http.StatusCreated, http.MethodPost, "/api/room-types", map[string]any{"code": "seminar", "name": "Seminar"})
	var teacher teacher
	a.must(http.StatusCreated, http.MethodPost, "/api/teachers", map[string]any{"full_name": "Synthetic Teacher", "short_name": "S. Teacher"}).decode(t, &teacher)
	var group group
	a.must(http.StatusCreated, http.MethodPost, "/api/groups", map[string]any{"name": "SYN-G", "size": 10}).decode(t, &group)
	var discipline discipline
	a.must(http.StatusCreated, http.MethodPost, "/api/disciplines", map[string]any{"name": "Synthetic Subject"}).decode(t, &discipline)
	for _, key := range []string{"syn-a", "syn-b"} {
		body := map[string]any{"discipline_id": discipline.ID, "kind": "seminar", "teacher_id": teacher.ID, "room_type": "seminar", "weekly_count": 1, "biweekly_count": 0, "audience": []map[string]any{{"group_id": group.ID, "division": "", "part": 0}}, "department_key": key}
		var item curriculumItem
		a.must(http.StatusCreated, http.MethodPost, "/api/curriculum-items", body).decode(t, &item)
		if item.TeacherID != teacher.ID || item.DepartmentKey != key {
			t.Fatalf("item department/teacher: %+v", item)
		}
	}
	a.must(http.StatusOK, http.MethodPut, "/api/time-grid", map[string]any{"days": 6, "periods_per_day": 7})
	if err := a.st.EnsureAcademicPeriod(t.Context(), "synthetic"); err != nil {
		t.Fatal(err)
	}
	version, err := a.st.CreateDatasetVersion(t.Context(), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SnapshotActiveInput(t.Context(), a.st.Queries, version); err != nil {
		t.Fatal(err)
	}
	p, err := a.st.LoadProblemVersion(t.Context(), version)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Lessons) != 2 || p.Lessons[0].DepartmentKey != "syn-a" || p.Lessons[1].DepartmentKey != "syn-b" {
		t.Fatalf("versioned lesson departments: %+v", p.Lessons)
	}
	if got := domain.NormalizeDepartmentAlias("  Кафедра   Ёлки "); got != "кафедра ёлки" {
		t.Fatalf("normalized %q", got)
	}
	if _, err := a.st.ListCurriculumItems(t.Context()); err != nil {
		t.Fatal(err)
	}
}
