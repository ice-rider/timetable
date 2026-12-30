-- +goose Up
CREATE TABLE external_pe (
    source_id text PRIMARY KEY CHECK (source_id <> ''),
    source_sheet text NOT NULL CHECK (source_sheet <> ''),
    source_row integer NOT NULL CHECK (source_row > 0),
    group_id bigint NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    division text NOT NULL DEFAULT '',
    part smallint NOT NULL DEFAULT 0,
    day smallint NOT NULL CHECK (day BETWEEN 0 AND 6),
    declared_period smallint NOT NULL CHECK (declared_period BETWEEN 1 AND 16),
    start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute smallint NOT NULL CHECK (end_minute BETWEEN 1 AND 1439 AND start_minute < end_minute),
    weeks bigint NOT NULL DEFAULT 0 CHECK (weeks BETWEEN 0 AND 4503599627370495),
    teacher_ids bigint[] NOT NULL DEFAULT '{}',
    CHECK ((division = '' AND part = 0) OR (division <> '' AND part BETWEEN 1 AND 255))
);

-- +goose Down
DROP TABLE external_pe;
