package api

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCurriculumItemTeacherTeamCRUD(t *testing.T) {
	a := newTestAPI(t)
	a.create("/api/room-types", map[string]string{"code": "lecture", "name": "Synthetic lecture room"})
	firstTeacherID := a.create("/api/teachers", map[string]string{"full_name": "Synthetic Teacher A", "short_name": "A"})
	secondTeacherID := a.create("/api/teachers", map[string]string{"full_name": "Synthetic Teacher B", "short_name": "B"})
	disciplineID := a.create("/api/disciplines", map[string]string{"name": "Synthetic Joint Course"})
	groupID := a.create("/api/groups", map[string]any{"name": "SYN-01", "course": 1, "size": 20})

	input := map[string]any{
		"discipline_id":  disciplineID,
		"kind":           "lecture",
		"teacher_ids":    []int64{firstTeacherID, secondTeacherID},
		"room_type":      "lecture",
		"weekly_count":   1,
		"biweekly_count": 0,
		"audience":       []map[string]any{{"group_id": groupID}},
	}
	var created curriculumItem
	a.must(http.StatusCreated, http.MethodPost, "/api/curriculum-items", input).decode(t, &created)
	assertTeacherTeam(t, created, []int64{firstTeacherID, secondTeacherID}, firstTeacherID, "joint")
	path := fmt.Sprintf("/api/curriculum-items/%d", created.ID)

	var fetched curriculumItem
	a.must(http.StatusOK, http.MethodGet, path, nil).decode(t, &fetched)
	assertTeacherTeam(t, fetched, []int64{firstTeacherID, secondTeacherID}, firstTeacherID, "joint")

	// Reordering the team changes its primary member; the legacy teacher_id may
	// be omitted or supplied only when it matches the first teacher_ids entry.
	input["teacher_ids"] = []int64{secondTeacherID, firstTeacherID}
	input["teacher_id"] = secondTeacherID
	var updated curriculumItem
	a.must(http.StatusOK, http.MethodPut, path, input).decode(t, &updated)
	assertTeacherTeam(t, updated, []int64{secondTeacherID, firstTeacherID}, secondTeacherID, "joint")

	a.expectErr(http.StatusUnprocessableEntity, "validation_failed", http.MethodPut, path, map[string]any{
		"discipline_id":  disciplineID,
		"kind":           "lecture",
		"teacher_id":     firstTeacherID,
		"teacher_ids":    []int64{secondTeacherID, firstTeacherID},
		"room_type":      "lecture",
		"weekly_count":   1,
		"biweekly_count": 0,
		"audience":       []map[string]any{{"group_id": groupID}},
	})

	// The existing teacher_id query filter matches any member of the team.
	var filtered []curriculumItem
	a.must(http.StatusOK, http.MethodGet,
		fmt.Sprintf("/api/curriculum-items?teacher_id=%d", firstTeacherID), nil,
	).decode(t, &filtered)
	if len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("filter by the second team member returned %+v", filtered)
	}

	a.must(http.StatusNoContent, http.MethodDelete, path, nil)
	a.expectErr(http.StatusNotFound, "not_found", http.MethodGet, path, nil)
}

func assertTeacherTeam(t *testing.T, item curriculumItem, wantIDs []int64, wantPrimary int64, wantMode string) {
	t.Helper()
	if item.TeacherID != wantPrimary {
		t.Errorf("teacher_id = %d, want first team member %d", item.TeacherID, wantPrimary)
	}
	if len(item.TeacherIDs) != len(wantIDs) {
		t.Fatalf("teacher_ids = %v, want %v", item.TeacherIDs, wantIDs)
	}
	for i, id := range wantIDs {
		if item.TeacherIDs[i] != id {
			t.Errorf("teacher_ids = %v, want ordered IDs %v", item.TeacherIDs, wantIDs)
			break
		}
	}
	if item.TeacherMode != wantMode {
		t.Errorf("teacher_mode = %q, want %q", item.TeacherMode, wantMode)
	}
}
