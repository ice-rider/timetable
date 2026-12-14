-- +goose Up
CREATE TABLE dated_teacher_blocks (
    teacher_id bigint NOT NULL REFERENCES teachers(id) ON DELETE CASCADE,
    source text NOT NULL CHECK (source <> ''),
    meeting_date date NOT NULL,
    period smallint NOT NULL CHECK (period BETWEEN 1 AND 16),
    PRIMARY KEY (teacher_id, source, meeting_date, period)
);

-- +goose Down
DROP TABLE dated_teacher_blocks;
