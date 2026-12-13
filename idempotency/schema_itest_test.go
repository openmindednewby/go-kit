package idempotency_test

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/openmindednewby/go-kit/idempotency"
	"github.com/openmindednewby/go-kit/inbox"
	"github.com/openmindednewby/go-kit/pgtest"
)

const inboxBlock = 1000

func TestMigrations_WithInboxInSameDatabase_PutBothModulesInPlatformSchema(t *testing.T) {
	both := withInbox(t, idempotency.Migrations())
	db := pgtest.New(t, both)

	n := db.Count(t, "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'platform' "+
		"AND table_name IN ('idempotency_keys', 'inbox_events', 'inbox_watermarks')")

	if n != 3 {
		t.Fatalf("platform tables = %d; want 3 (idempotency_keys, inbox_events, inbox_watermarks)", n)
	}
}

func withInbox(t *testing.T, base fs.FS) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	copyInto(t, out, base, 0)
	copyInto(t, out, inbox.Migrations(), inboxBlock)
	return out
}

func copyInto(t *testing.T, out fstest.MapFS, src fs.FS, block int) {
	t.Helper()
	names, err := fs.Glob(src, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("glob migrations: %v, %d files", err, len(names))
	}
	for _, name := range names {
		prefix, rest, ok := strings.Cut(name, "_")
		var version int
		if _, err := fmt.Sscanf(prefix, "%d", &version); !ok || err != nil {
			t.Fatalf("migration %s has no version prefix: %v", name, err)
		}
		data, err := fs.ReadFile(src, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		out[fmt.Sprintf("%05d_%s", block+version, rest)] = &fstest.MapFile{Data: data}
	}
}
