-- name: ListFaculties :many
SELECT key, name FROM faculties ORDER BY key;

-- name: GetFaculty :one
SELECT key, name FROM faculties WHERE key=$1;

-- name: UpsertFaculty :one
INSERT INTO faculties(key,name) VALUES ($1,$2) ON CONFLICT(key) DO UPDATE SET name=excluded.name RETURNING key,name;

-- name: ListDepartments :many
SELECT key,name,faculty_key FROM departments ORDER BY key;

-- name: GetDepartment :one
SELECT key,name,faculty_key FROM departments WHERE key=$1;

-- name: UpsertDepartment :one
INSERT INTO departments(key,name,faculty_key) VALUES ($1,$2,$3)
ON CONFLICT(key) DO UPDATE SET name=excluded.name,faculty_key=excluded.faculty_key RETURNING key,name,faculty_key;

-- name: ListDepartmentAliases :many
SELECT department_key,alias,normalized,verified FROM department_aliases ORDER BY normalized,department_key;

-- name: UpsertDepartmentAlias :exec
INSERT INTO department_aliases(department_key,alias,normalized,verified) VALUES ($1,$2,$3,$4)
ON CONFLICT(department_key,normalized) DO UPDATE SET alias=excluded.alias,verified=excluded.verified;

-- name: ResolveDepartmentAlias :many
SELECT DISTINCT department_key FROM department_aliases WHERE normalized=$1 AND verified ORDER BY department_key;

-- name: ListTeacherDepartments :many
SELECT teacher_id,department_key FROM teacher_departments ORDER BY teacher_id,department_key;

-- name: AddTeacherDepartment :exec
INSERT INTO teacher_departments(teacher_id,department_key) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: DeleteTeacherDepartment :execrows
DELETE FROM teacher_departments WHERE teacher_id=$1 AND department_key=$2;

-- name: ListDepartmentsOfTeacher :many
SELECT department_key FROM teacher_departments WHERE teacher_id=$1 ORDER BY department_key;

-- name: ClearTeacherDepartments :exec
DELETE FROM teacher_departments WHERE teacher_id=$1;
