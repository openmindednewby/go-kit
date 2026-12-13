-- +goose Up
CREATE TABLE ledger.settlements (
    settle_key text PRIMARY KEY,
    digest text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER settlements_insert_only BEFORE UPDATE OR DELETE ON ledger.settlements
    FOR EACH ROW EXECUTE FUNCTION ledger.ledger_insert_only();
CREATE TRIGGER settlements_no_truncate BEFORE TRUNCATE ON ledger.settlements
    FOR EACH STATEMENT EXECUTE FUNCTION ledger.ledger_insert_only();

-- +goose StatementBegin
DO $$
DECLARE
    grantee_name text;
BEGIN
    FOR grantee_name IN
        SELECT DISTINCT grantee FROM information_schema.role_table_grants
        WHERE table_schema = 'ledger'
          AND table_name = 'settlements'
          AND privilege_type IN ('UPDATE', 'DELETE', 'TRUNCATE')
          AND grantee <> current_user
    LOOP
        EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE ON ledger.settlements FROM %I', grantee_name);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE ledger.settlements;
