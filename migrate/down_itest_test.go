package migrate_test

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/openmindednewby/go-kit/frozen"
	"github.com/openmindednewby/go-kit/history"
	"github.com/openmindednewby/go-kit/idempotency"
	"github.com/openmindednewby/go-kit/inbox"
	"github.com/openmindednewby/go-kit/numberseries"
	"github.com/openmindednewby/go-kit/outbox"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
)

func platformPackages() map[string]fs.FS {
	return map[string]fs.FS{
		"frozen": frozen.Migrations(), "history": history.Migrations(), "idempotency": idempotency.Migrations(), "inbox": inbox.Migrations(),
		"numberseries": numberseries.Migrations(), "outbox": outbox.Migrations(),
	}
}

func files(t *testing.T, source fs.FS) []string {
	t.Helper()
	names, err := fs.Glob(source, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	return names
}

func read(t *testing.T, source fs.FS, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(source, name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDown_OfThePackagesInAnyOrder_EndsWithoutTheSharedSchema(t *testing.T) {
	packages := platformPackages()
	all, names := fstest.MapFS{}, []string{}
	for name := range packages {
		names = append(names, name)
	}
	slices.Sort(names)
	for i, name := range names {
		for j, file := range files(t, packages[name]) {
			all[fmt.Sprintf("%05d_%s.sql", 100*(i+1)+j, name)] = &fstest.MapFile{Data: read(t, packages[name], file)}
		}
	}

	for first := range names {
		db := pgtest.New(t, all)
		migrator, err := pg.Open(t.Context(), db.MigratorDSN()+"&default_query_exec_mode=simple_protocol")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(migrator.Close)
		order := slices.Concat(names[first:], names[:first])

		for _, name := range order {
			for _, file := range slices.Backward(files(t, packages[name])) {
				_, down, _ := strings.Cut(string(read(t, packages[name], file)), "-- +goose Down")
				if _, err := migrator.Exec(t.Context(), down); err != nil {
					t.Fatalf("order %v: down of %s %s: %v", order, name, file, err)
				}
			}
		}

		if n := db.Count(t, "SELECT count(*) FROM pg_namespace WHERE nspname = 'platform'"); n != 0 {
			t.Errorf("order %v leaves the schema platform; want it gone", order)
		}
	}
}
