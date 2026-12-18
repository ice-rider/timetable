-- +goose Up
ALTER TABLE groups
    ADD COLUMN vuc_day text NOT NULL DEFAULT ''
        CHECK (vuc_day IN ('', 'MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU')),
    ADD COLUMN vuc_day_note text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE groups DROP COLUMN vuc_day_note, DROP COLUMN vuc_day;
