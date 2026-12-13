-- +goose Up
ALTER TABLE ledger.holds
    ADD COLUMN captured numeric(78, 0) NOT NULL DEFAULT 0,
    ADD COLUMN released_at timestamptz,
    ADD CONSTRAINT holds_captured_within_amount CHECK (captured >= 0 AND captured <= amount);

-- +goose Down
ALTER TABLE ledger.holds
    DROP CONSTRAINT holds_captured_within_amount,
    DROP COLUMN released_at,
    DROP COLUMN captured;
