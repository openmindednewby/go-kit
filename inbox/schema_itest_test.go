package inbox_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/inbox"
	"github.com/openmindednewby/go-kit/pgtest"
)

func TestMigrations_WithFreshDatabase_PutInboxTablesInPlatformSchema(t *testing.T) {
	db := pgtest.New(t, inbox.Migrations())

	n := db.Count(t, "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'platform' "+
		"AND table_name IN ('inbox_events', 'inbox_watermarks')")

	if n != 2 {
		t.Fatalf("inbox tables in schema platform = %d; want 2", n)
	}
}
