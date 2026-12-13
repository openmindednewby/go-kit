-- +goose Up
CREATE SCHEMA ledger;
ALTER TABLE journals SET SCHEMA ledger;
ALTER TABLE entries SET SCHEMA ledger;
ALTER TABLE holds SET SCHEMA ledger;
ALTER TABLE account_books SET SCHEMA ledger;
ALTER FUNCTION ledger_journal_balanced() SET SCHEMA ledger;
ALTER FUNCTION ledger.ledger_journal_balanced() SET search_path = ledger, pg_temp;
ALTER FUNCTION ledger_insert_only() SET SCHEMA ledger;
ALTER FUNCTION ledger.ledger_insert_only() SET search_path = ledger, pg_temp;

-- +goose Down
ALTER FUNCTION ledger.ledger_insert_only() RESET search_path;
ALTER FUNCTION ledger.ledger_insert_only() SET SCHEMA public;
ALTER FUNCTION ledger.ledger_journal_balanced() RESET search_path;
ALTER FUNCTION ledger.ledger_journal_balanced() SET SCHEMA public;
ALTER TABLE ledger.account_books SET SCHEMA public;
ALTER TABLE ledger.holds SET SCHEMA public;
ALTER TABLE ledger.entries SET SCHEMA public;
ALTER TABLE ledger.journals SET SCHEMA public;
DROP SCHEMA ledger;
