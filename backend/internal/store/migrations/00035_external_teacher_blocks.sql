-- +goose Up
CREATE TABLE external_teacher_blocks (
    teacher_id bigint NOT NULL REFERENCES teachers(id) ON DELETE CASCADE,
    day smallint NOT NULL CHECK (day BETWEEN 0 AND 6),
    period smallint NOT NULL CHECK (period BETWEEN 1 AND 16),
    PRIMARY KEY (teacher_id, day, period)
);

-- +goose Down
DROP TABLE external_teacher_blocks;
