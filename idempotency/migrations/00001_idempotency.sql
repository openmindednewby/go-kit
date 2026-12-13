-- +goose Up
CREATE TABLE idempotency_keys (
    tenant_id     text NOT NULL,
    user_sub      text NOT NULL,
    route         text NOT NULL,
    idem_key      text NOT NULL,
    request_hash  bytea NOT NULL,
    status_code   integer,
    content_type  text NOT NULL DEFAULT '',
    response_body bytea,
    created_at    timestamptz NOT NULL DEFAULT now(),
    completed_at  timestamptz,
    PRIMARY KEY (tenant_id, user_sub, route, idem_key)
);

-- +goose Down
DROP TABLE idempotency_keys;
