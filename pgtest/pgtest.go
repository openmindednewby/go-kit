package pgtest

import (
	"io/fs"
	"testing"

	"github.com/openmindednewby/go-kit/pg"
)

type DB struct {
	pool *pg.Pool
}

func New(t testing.TB, _ fs.FS) *DB {
	t.Helper()
	if testing.Short() {
		t.Skip("pgtest: Postgres integration test skipped in -short")
	}
	t.Fatal("pgtest: not implemented")
	return nil
}

func (d *DB) Pool() *pg.Pool { return d.pool }

func (d *DB) AppDSN() string { return "" }

func (d *DB) MigratorDSN() string { return "" }

func (d *DB) Exec(t testing.TB, _ string, _ ...any) {
	t.Helper()
	t.Fatal("pgtest: not implemented")
}

func (d *DB) Count(t testing.TB, _ string, _ ...any) int {
	t.Helper()
	t.Fatal("pgtest: not implemented")
	return 0
}

func (d *DB) AssertQueryCount(t testing.TB, _ int, _ func()) {
	t.Helper()
	t.Fatal("pgtest: not implemented")
}

func (d *DB) AssertPlan(t testing.TB, _ string, _ ...any) {
	t.Helper()
	t.Fatal("pgtest: not implemented")
}
