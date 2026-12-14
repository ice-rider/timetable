-- +goose Up
ALTER TABLE curriculum_items
    ADD COLUMN preferred_slots jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN display_room text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE curriculum_items DROP COLUMN display_room, DROP COLUMN preferred_slots;
