-- +goose Up
CREATE TABLE inbox_watermarks (
    provider      text PRIMARY KEY,
    pruned_before timestamptz NOT NULL
);

-- +goose Down
DROP TABLE inbox_watermarks;
