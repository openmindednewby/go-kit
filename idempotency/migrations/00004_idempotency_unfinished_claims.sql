-- +goose Up
CREATE INDEX idempotency_keys_unfinished_claimed_at ON idempotency_keys (claimed_at) WHERE status_code IS NULL;

-- +goose Down
DROP INDEX idempotency_keys_unfinished_claimed_at;
