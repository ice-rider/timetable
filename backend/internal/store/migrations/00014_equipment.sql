-- +goose Up
ALTER TABLE rooms ADD COLUMN equipment text[] NOT NULL DEFAULT '{}';
ALTER TABLE curriculum_items ADD COLUMN required_equipment text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE curriculum_items DROP COLUMN required_equipment;
ALTER TABLE rooms DROP COLUMN equipment;
