-- +goose Up
ALTER TABLE rooms
    ADD COLUMN source_department text NOT NULL DEFAULT '',
    ADD COLUMN source_floor text NOT NULL DEFAULT '',
    ADD COLUMN source_status text NOT NULL DEFAULT '';

-- The working projection recreates numeric IDs during activation.
CREATE TABLE room_department_confirmations (
    building_name text NOT NULL,
    room_name text NOT NULL,
    shared boolean NOT NULL,
    confirmed_source text NOT NULL,
    PRIMARY KEY (building_name, room_name)
);

CREATE TABLE room_department_members (
    building_name text NOT NULL,
    room_name text NOT NULL,
    department_key text NOT NULL REFERENCES departments(key) ON DELETE RESTRICT,
    PRIMARY KEY (building_name, room_name, department_key),
    FOREIGN KEY (building_name, room_name)
        REFERENCES room_department_confirmations(building_name, room_name) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE room_department_members;
DROP TABLE room_department_confirmations;
ALTER TABLE rooms DROP COLUMN source_status, DROP COLUMN source_floor, DROP COLUMN source_department;
