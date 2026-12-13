package pgtest

import (
	"context"
	"io/fs"
	"os"
	"sync"
	"testing"

	"github.com/openmindednewby/go-kit/migrate"
	"github.com/openmindednewby/go-kit/pg"
)

const DSNEnv = "GOKIT_TEST_PG_DSN"

type DB struct {
	pool     *pg.Pool
	poolOnce sync.Once
	t        testing.TB
	admin    *pg.Pool
	trace    *recorder
	names    names
	appDSN   string
	migDSN   string
}

func New(t testing.TB, migrations fs.FS) *DB {
	t.Helper()
	if testing.Short() {
		t.Skip("pgtest: Postgres integration test skipped in -short")
	}
	serverDSN := os.Getenv(DSNEnv)
	if serverDSN == "" {
		t.Fatalf("pgtest: %s is empty; the gate starts a Postgres container and sets it", DSNEnv)
	}
	ctx := context.Background()
	d := &DB{names: newNames(), trace: &recorder{}}
	d.provision(ctx, t, serverDSN)
	if migrations != nil {
		if err := migrate.Up(ctx, d.migDSN, migrations); err != nil {
			t.Fatalf("pgtest: migrate: %v", err)
		}
	}
	d.t = t
	return d
}

// Pool opens the app-role pool (with the query recorder) on first use, so an unused DB holds no app connection.
func (d *DB) Pool() *pg.Pool {
	d.poolOnce.Do(func() {
		pool, err := pg.Open(context.Background(), d.appDSN, pg.WithTracer(d.trace))
		if err != nil {
			d.t.Fatalf("pgtest: open app pool: %v", err)
		}
		d.t.Cleanup(pool.Close)
		d.pool = pool
	})
	return d.pool
}

func (d *DB) AppDSN() string { return d.appDSN }

func (d *DB) MigratorDSN() string { return d.migDSN }

func (d *DB) AppRole() string { return d.names.app }

func (d *DB) MigratorRole() string { return d.names.mig }

func (d *DB) Exec(t testing.TB, sql string, args ...any) {
	t.Helper()
	if _, err := d.admin.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("pgtest: exec %q: %v", sql, err)
	}
}

func (d *DB) ExecAsApp(ctx context.Context, sql string) error {
	pool, err := pg.Open(ctx, d.appDSN)
	if err != nil {
		return err
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, sql)
	return err
}

func (d *DB) Count(t testing.TB, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := d.admin.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("pgtest: count %q: %v", sql, err)
	}
	return n
}
