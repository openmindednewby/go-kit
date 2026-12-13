package migrate_test

import (
	"context"
	"io/fs"
	"os"
	"testing"

	"github.com/openmindednewby/go-kit/migrate"
)

func outOfOrderFS(t *testing.T, step string) fs.FS {
	t.Helper()
	sub, err := fs.Sub(os.DirFS("testdata"), "outoforder/"+step)
	if err != nil {
		t.Fatalf("testdata: %v", err)
	}
	return sub
}

func TestUp_WithNewLowerNumberedFile_AppliesIt(t *testing.T) {
	dsn := liveDSN(t)
	p := reset(t, dsn)
	if _, err := p.Exec(context.Background(), "DROP TABLE IF EXISTS ooo_a, ooo_b, ooo_c"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := migrate.Up(context.Background(), dsn, outOfOrderFS(t, "first")); err != nil {
		t.Fatalf("first Up: %v", err)
	}

	err := migrate.Up(context.Background(), dsn, outOfOrderFS(t, "second"))

	var table *string
	if scanErr := p.QueryRow(context.Background(), "SELECT to_regclass('ooo_b')::text").Scan(&table); err != nil || scanErr != nil || table == nil {
		t.Fatalf("second Up = %v, ooo_b = %v (%v); want nil and the table created by 00002", err, table, scanErr)
	}
}
