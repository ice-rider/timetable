package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

type facultyInput struct {
	Name string `json:"name"`
}

func (in *facultyInput) validate() error {
	var v validator
	v.text("name", &in.Name, 1, maxNameLen)
	return v.err()
}

type departmentInput struct {
	Name       string `json:"name"`
	FacultyKey string `json:"faculty_key,omitempty"`
}

func (in *departmentInput) validate() error {
	var v validator
	v.text("name", &in.Name, 1, maxNameLen)
	in.FacultyKey = strings.TrimSpace(in.FacultyKey)
	if in.FacultyKey != "" {
		v.code("faculty_key", in.FacultyKey)
	}
	return v.err()
}

type aliasInput struct {
	DepartmentKey string `json:"department_key"`
	Alias         string `json:"alias"`
	Verified      bool   `json:"verified"`
}

func (in *aliasInput) validate() error {
	var v validator
	v.code("department_key", in.DepartmentKey)
	v.text("alias", &in.Alias, 1, maxNameLen)
	return v.err()
}

type teacherDepartmentsInput struct {
	DepartmentKeys []string `json:"department_keys"`
}

func (in *teacherDepartmentsInput) validate() error {
	var v validator
	if in.DepartmentKeys == nil {
		v.addf("department_keys", "is required (use [] to clear)")
	}
	seen := map[string]bool{}
	for _, key := range in.DepartmentKeys {
		v.code("department_keys", key)
		if seen[key] {
			v.addf("department_keys", "contains duplicate key")
		}
		seen[key] = true
	}
	return v.err()
}

func toDepartment(x db.Department) domain.Department {
	return domain.Department{Key: x.Key, Name: x.Name, FacultyKey: x.FacultyKey.String}
}

func (s *server) listFaculties(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		rows, err := q.ListFaculties(ctx)
		return mapSlice(rows, func(x db.Faculty) domain.Faculty { return domain.Faculty{Key: x.Key, Name: x.Name} }), err
	})
}

func (s *server) putFaculty(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var in facultyInput
	if !s.decode(w, r, &in) {
		return
	}
	var v validator
	v.code("key", key)
	if err := v.err(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	s.mutate(w, r, mutation{entity: "faculty", entityID: key, op: opWrite, status: http.StatusOK, run: func(ctx context.Context, q *db.Queries, c *store.Change) (any, error) {
		before, err := q.GetFaculty(ctx, key)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			c.Before = domain.Faculty{Key: before.Key, Name: before.Name}
		}
		row, err := q.UpsertFaculty(ctx, db.UpsertFacultyParams{Key: key, Name: in.Name})
		out := domain.Faculty{Key: row.Key, Name: row.Name}
		c.After = out
		return out, err
	}})
}

func (s *server) listDepartments(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		rows, err := q.ListDepartments(ctx)
		return mapSlice(rows, toDepartment), err
	})
}

func (s *server) putDepartment(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var in departmentInput
	if !s.decode(w, r, &in) {
		return
	}
	var v validator
	v.code("key", key)
	if err := v.err(); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	s.mutate(w, r, mutation{entity: "department", entityID: key, op: opWrite, status: http.StatusOK, run: func(ctx context.Context, q *db.Queries, c *store.Change) (any, error) {
		before, err := q.GetDepartment(ctx, key)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			c.Before = toDepartment(before)
		}
		row, err := q.UpsertDepartment(ctx, db.UpsertDepartmentParams{Key: key, Name: in.Name, FacultyKey: pgtype.Text{String: in.FacultyKey, Valid: in.FacultyKey != ""}})
		out := toDepartment(row)
		c.After = out
		return out, err
	}})
}

func (s *server) listDepartmentAliases(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		if name != "" {
			keys, err := q.ResolveDepartmentAlias(ctx, domain.NormalizeDepartmentAlias(name))
			if err != nil {
				return nil, err
			}
			status := "unresolved"
			key := ""
			if len(keys) == 1 {
				status = "resolved"
				key = keys[0]
			}
			if len(keys) > 1 {
				status = "ambiguous"
			}
			return map[string]any{"status": status, "department_key": key, "candidate_count": len(keys)}, nil
		}
		rows, err := q.ListDepartmentAliases(ctx)
		return mapSlice(rows, func(x db.DepartmentAlias) domain.DepartmentAlias {
			return domain.DepartmentAlias{DepartmentKey: x.DepartmentKey, Alias: x.Alias, Normalized: x.Normalized, Verified: x.Verified}
		}), err
	})
}

func (s *server) putDepartmentAlias(w http.ResponseWriter, r *http.Request) {
	var in aliasInput
	if !s.decode(w, r, &in) {
		return
	}
	value := domain.DepartmentAlias{DepartmentKey: in.DepartmentKey, Alias: in.Alias, Normalized: domain.NormalizeDepartmentAlias(in.Alias), Verified: in.Verified}
	s.mutate(w, r, mutation{entity: "department_alias", entityID: in.DepartmentKey + ":" + value.Normalized, op: opWrite, status: http.StatusOK, run: func(ctx context.Context, q *db.Queries, c *store.Change) (any, error) {
		if err := q.UpsertDepartmentAlias(ctx, db.UpsertDepartmentAliasParams{DepartmentKey: value.DepartmentKey, Alias: value.Alias, Normalized: value.Normalized, Verified: value.Verified}); err != nil {
			return nil, err
		}
		c.After = value
		return value, nil
	}})
}

func (s *server) getTeacherDepartments(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		if _, err := q.GetTeacher(ctx, id); err != nil {
			return nil, orNotFound(err, "teacher")
		}
		return q.ListDepartmentsOfTeacher(ctx, id)
	})
}

func (s *server) putTeacherDepartments(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var in teacherDepartmentsInput
	if !s.decode(w, r, &in) {
		return
	}
	s.mutate(w, r, mutation{entity: "teacher_departments", entityID: idString(id), op: opWrite, status: http.StatusOK, run: func(ctx context.Context, q *db.Queries, c *store.Change) (any, error) {
		if _, err := q.GetTeacher(ctx, id); err != nil {
			return nil, orNotFound(err, "teacher")
		}
		before, err := q.ListDepartmentsOfTeacher(ctx, id)
		if err != nil {
			return nil, err
		}
		c.Before = before
		if err := q.ClearTeacherDepartments(ctx, id); err != nil {
			return nil, err
		}
		for _, key := range in.DepartmentKeys {
			if err := q.AddTeacherDepartment(ctx, db.AddTeacherDepartmentParams{TeacherID: id, DepartmentKey: key}); err != nil {
				return nil, err
			}
		}
		after, err := q.ListDepartmentsOfTeacher(ctx, id)
		c.After = after
		return after, err
	}})
}
