-- +goose Up
CREATE TABLE inbox_events (
    provider    text NOT NULL,
    body_hash   text NOT NULL,
    event_id    text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, body_hash)
);

-- +goose Down
DROP TABLE inbox_events;
