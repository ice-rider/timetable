package diff

import (
	"reflect"
	"testing"
)

func TestCompareStableLessonMoveIsOneChange(t *testing.T) {
	before := []Placement{{LessonID: 17, Placed: true, Day: 1, Period: 2, Weeks: []int{1, 3}, RoomID: 4, TeacherIDs: []int64{8}}}
	after := []Placement{{LessonID: 17, Placed: true, Day: 2, Period: 3, Weeks: []int{1, 3}, RoomID: 5, TeacherIDs: []int64{8}}}
	got := Compare(before, after)
	if got.Added != 0 || got.Removed != 0 || got.Changed != 1 || len(got.Changes) != 1 {
		t.Fatalf("move diff = %+v, want exactly one changed occurrence", got)
	}
	if want := []string{"time", "room"}; !reflect.DeepEqual(got.Changes[0].Fields, want) {
		t.Fatalf("changed fields=%v, want %v", got.Changes[0].Fields, want)
	}
}

func TestCompareWeekAndAudienceChanges(t *testing.T) {
	before := []Placement{{LessonID: 21, Placed: true, Day: 1, Period: 1, Weeks: []int{2}, Audience: []string{"g1:a"}}}
	after := []Placement{{LessonID: 21, Placed: true, Day: 1, Period: 1, Weeks: []int{3}, Audience: []string{"g1:b"}}}
	got := Compare(before, after)
	if got.Changed != 1 || !reflect.DeepEqual(got.Changes[0].Fields, []string{"weeks", "audience"}) {
		t.Fatalf("week/audience diff = %+v", got)
	}
}
