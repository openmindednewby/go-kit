package ledger_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"github.com/openmindednewby/go-kit/pgtest"
)

func TestMigrations_WithFreshDatabase_PutLedgerTablesInLedgerSchema(t *testing.T) {
	db := pgtest.New(t, ledger.Migrations())

	n := db.Count(t, "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'ledger' "+
		"AND table_name IN ('journals', 'entries', 'holds', 'account_books')")

	if n != 4 {
		t.Fatalf("ledger tables in schema ledger = %d; want 4", n)
	}
}
