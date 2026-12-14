// Package diff compares immutable schedule snapshots by stable lesson occurrence ID.
package diff

import (
	"slices"
	"sort"
)

// Placement is the comparable, snapshot-independent view of one lesson occurrence.
type Placement struct {
	LessonID   int64    `json:"lesson_id"`
	Placed     bool     `json:"placed"`
	Day        int      `json:"day,omitempty"`
	Period     int      `json:"period,omitempty"`
	Parity     string   `json:"parity,omitempty"`
	Weeks      []int    `json:"weeks,omitempty"`
	RoomID     int64    `json:"room_id,omitempty"`
	Audience   []string `json:"audience,omitempty"`
	TeacherIDs []int64  `json:"teacher_ids,omitempty"`
}

// Change describes one added, removed, or modified stable occurrence.
type Change struct {
	LessonID int64      `json:"lesson_id"`
	Kind     string     `json:"kind"`
	Fields   []string   `json:"fields,omitempty"`
	Before   *Placement `json:"before,omitempty"`
	After    *Placement `json:"after,omitempty"`
}

// Result contains a deterministic schedule diff.
type Result struct {
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Changed int      `json:"changed"`
	Changes []Change `json:"changes"`
}

// Compare matches occurrences by stable lesson ID, so moving an occurrence remains one change.
func Compare(before, after []Placement) Result {
	a, b := index(before), index(after)
	ids := make([]int64, 0, len(a)+len(b))
	seen := make(map[int64]struct{}, len(a)+len(b))
	for id := range a {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range b {
		if _, ok := seen[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := Result{Changes: make([]Change, 0)}
	for _, id := range ids {
		old, hadOld := a[id]
		next, hasNext := b[id]
		switch {
		case !hadOld:
			copy := next
			out.Changes = append(out.Changes, Change{LessonID: id, Kind: "added", After: &copy})
			out.Added++
		case !hasNext:
			copy := old
			out.Changes = append(out.Changes, Change{LessonID: id, Kind: "removed", Before: &copy})
			out.Removed++
		default:
			fields := changedFields(old, next)
			if len(fields) > 0 {
				oldCopy, nextCopy := old, next
				out.Changes = append(out.Changes, Change{LessonID: id, Kind: "changed", Fields: fields, Before: &oldCopy, After: &nextCopy})
				out.Changed++
			}
		}
	}
	return out
}

func index(rows []Placement) map[int64]Placement {
	out := make(map[int64]Placement, len(rows))
	for _, row := range rows {
		out[row.LessonID] = row
	}
	return out
}

func changedFields(a, b Placement) []string {
	fields := make([]string, 0, 6)
	if a.Placed != b.Placed {
		fields = append(fields, "placement")
	}
	if a.Day != b.Day || a.Period != b.Period || a.Parity != b.Parity {
		fields = append(fields, "time")
	}
	if !slices.Equal(a.Weeks, b.Weeks) {
		fields = append(fields, "weeks")
	}
	if a.RoomID != b.RoomID {
		fields = append(fields, "room")
	}
	if !slices.Equal(a.Audience, b.Audience) {
		fields = append(fields, "audience")
	}
	if !slices.Equal(a.TeacherIDs, b.TeacherIDs) {
		fields = append(fields, "teachers")
	}
	return fields
}
