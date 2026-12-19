-- +goose Up
ALTER TABLE lessons ADD COLUMN draft_reserve boolean NOT NULL DEFAULT false;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM lessons WHERE draft_reserve)
       OR EXISTS (SELECT 1 FROM dataset_snapshots WHERE snapshot @> '{"Input":{"Lessons":[{"draft_reserve":true}]}}'::jsonb) THEN
        RAISE EXCEPTION 'cannot remove draft lesson reserve metadata while reserved lessons exist';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE lessons DROP COLUMN draft_reserve;
