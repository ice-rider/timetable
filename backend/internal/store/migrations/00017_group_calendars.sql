-- +goose Up
CREATE TABLE group_calendars (
    key text PRIMARY KEY CHECK (key <> ''),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object')
);

-- +goose Down
DROP TABLE group_calendars;
