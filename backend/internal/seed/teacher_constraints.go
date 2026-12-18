package seed

import (
	"context"

	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// Constraints entered through the availability and organisation editors are
// outside the portable source document. Keep them during incremental imports.
type preservedTeacherConstraints struct {
	names       map[int64]string
	dated       []db.ListDatedTeacherBlocksRow
	departments []db.TeacherDepartment
}

func captureTeacherConstraints(ctx context.Context, q *db.Queries, next *Dataset) (preservedTeacherConstraints, error) {
	captured := preservedTeacherConstraints{names: make(map[int64]string)}
	teachers, err := q.ListTeachers(ctx)
	if err != nil {
		return captured, err
	}
	oldCounts, newCounts := make(map[string]int), make(map[string]int)
	for _, teacher := range teachers {
		captured.names[teacher.ID] = teacher.FullName
		oldCounts[teacher.FullName]++
	}
	for _, teacher := range next.Teachers {
		newCounts[teacher.FullName]++
	}
	captured.dated, err = q.ListDatedTeacherBlocks(ctx)
	if err != nil {
		return captured, err
	}
	captured.departments, err = q.ListTeacherDepartments(ctx)
	if err != nil {
		return captured, err
	}
	matches := func(id int64) bool {
		name := captured.names[id]
		return name != "" && oldCounts[name] == 1 && newCounts[name] == 1
	}
	for _, block := range captured.dated {
		if !matches(block.TeacherID) {
			return captured, ErrTeacherConstraints
		}
	}
	for _, assignment := range captured.departments {
		if !matches(assignment.TeacherID) {
			return captured, ErrTeacherConstraints
		}
	}
	return captured, nil
}

func (c preservedTeacherConstraints) restore(ctx context.Context, q *db.Queries) error {
	teachers, err := q.ListTeachers(ctx)
	if err != nil {
		return err
	}
	ids := make(map[string]int64)
	for _, teacher := range teachers {
		ids[teacher.FullName] = teacher.ID
	}
	for _, block := range c.dated {
		if err := q.AddDatedTeacherBlock(ctx, db.AddDatedTeacherBlockParams{TeacherID: ids[c.names[block.TeacherID]], Source: block.Source, Date: block.Date, Period: block.Period}); err != nil {
			return err
		}
	}
	for _, assignment := range c.departments {
		if err := q.AddTeacherDepartment(ctx, db.AddTeacherDepartmentParams{TeacherID: ids[c.names[assignment.TeacherID]], DepartmentKey: assignment.DepartmentKey}); err != nil {
			return err
		}
	}
	return nil
}
