-- +goose Up
CREATE SEQUENCE idempotency_claim_version_seq OWNED BY idempotency_keys.claim_version;
SELECT setval('idempotency_claim_version_seq', GREATEST((SELECT max(claim_version) FROM idempotency_keys), 1));
ALTER TABLE idempotency_keys ALTER COLUMN claim_version SET DEFAULT nextval('idempotency_claim_version_seq');

-- +goose Down
ALTER TABLE idempotency_keys ALTER COLUMN claim_version SET DEFAULT 1;
DROP SEQUENCE idempotency_claim_version_seq;
