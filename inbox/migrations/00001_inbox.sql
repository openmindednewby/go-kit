-- +goose Up
CREATE TABLE inbox_events (
    provider     text NOT NULL,
    message_hash text NOT NULL,
    event_id     text NOT NULL,
    signed_at    timestamptz NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, message_hash)
);
CREATE INDEX inbox_events_provider_signed_at ON inbox_events (provider, signed_at);

-- +goose Down
DROP TABLE inbox_events;
