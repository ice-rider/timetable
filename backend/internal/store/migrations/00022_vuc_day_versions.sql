-- +goose Up
ALTER TABLE planning_versions ADD COLUMN vuc_day text CHECK (vuc_day IN ('MO','TH'));

-- +goose Down
ALTER TABLE planning_versions DROP COLUMN vuc_day;
