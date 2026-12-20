-- +goose Up
CREATE TABLE schedule_history_preferences (
    schedule_id bigint PRIMARY KEY REFERENCES schedules(id) ON DELETE CASCADE,
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object')
);

-- +goose StatementBegin
CREATE FUNCTION forbid_schedule_history_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'schedule history preference snapshot is immutable' USING ERRCODE = '23514';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER schedule_history_preferences_immutable BEFORE UPDATE ON schedule_history_preferences
    FOR EACH ROW EXECUTE FUNCTION forbid_schedule_history_update();

-- +goose Down
DROP TABLE schedule_history_preferences;
DROP FUNCTION forbid_schedule_history_update();
