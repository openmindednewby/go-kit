-- +goose Up
ALTER TABLE idempotency_keys ADD COLUMN claimed_at timestamptz NOT NULL DEFAULT now();
UPDATE idempotency_keys SET claimed_at = created_at;
CREATE INDEX idempotency_keys_completed_at ON idempotency_keys (completed_at) WHERE completed_at IS NOT NULL;

-- +goose Down
DROP INDEX idempotency_keys_completed_at;
ALTER TABLE idempotency_keys DROP COLUMN claimed_at;
