-- +goose Up
ALTER TABLE curriculum_items ADD COLUMN location_kind text NOT NULL DEFAULT 'physical_room'
    CHECK(location_kind IN ('physical_room','shared_facility','online','external'));
-- +goose Down
ALTER TABLE curriculum_items DROP COLUMN location_kind;
