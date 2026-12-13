-- +goose Up
ALTER TABLE idempotency_keys ADD COLUMN claim_version bigint NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE idempotency_keys DROP COLUMN claim_version;
