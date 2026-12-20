-- +goose Up
CREATE TABLE faculties (
    key text PRIMARY KEY CHECK (key <> ''),
    name text NOT NULL CHECK (name <> '')
);
CREATE TABLE departments (
    key text PRIMARY KEY CHECK (key <> ''),
    name text NOT NULL CHECK (name <> ''),
    faculty_key text REFERENCES faculties(key) ON UPDATE RESTRICT ON DELETE RESTRICT
);
-- A name can refer to several departments; only an explicit verified mapping is trusted.
CREATE TABLE department_aliases (
    department_key text NOT NULL REFERENCES departments(key) ON UPDATE RESTRICT ON DELETE CASCADE,
    alias text NOT NULL CHECK (alias <> ''),
    normalized text NOT NULL CHECK (normalized <> ''),
    verified boolean NOT NULL DEFAULT false,
    PRIMARY KEY (department_key, normalized)
);
CREATE INDEX department_aliases_lookup ON department_aliases(normalized) WHERE verified;
CREATE TABLE teacher_departments (
    teacher_id bigint NOT NULL REFERENCES teachers(id) ON DELETE CASCADE,
    department_key text NOT NULL REFERENCES departments(key) ON UPDATE RESTRICT ON DELETE RESTRICT,
    PRIMARY KEY (teacher_id, department_key)
);
ALTER TABLE curriculum_items ADD COLUMN department_key text REFERENCES departments(key) ON UPDATE RESTRICT ON DELETE RESTRICT;

-- +goose Down
ALTER TABLE curriculum_items DROP COLUMN department_key;
DROP TABLE teacher_departments;
DROP TABLE department_aliases;
DROP TABLE departments;
DROP TABLE faculties;
