package migrate_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/openmindednewby/go-kit/migrate"
	"github.com/openmindednewby/go-kit/pg"
)

const dsnEnv = "GOKIT_TEST_PG_DSN"

func liveDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv(dsnEnv)
	if testing.Short() {
		t.Skipf("migrate: live Postgres test needs %s and no -short", dsnEnv)
	}
	if dsn == "" {
		t.Fatalf("migrate: %s is empty; the gate starts a Postgres container and sets it", dsnEnv)
	}
	return dsn
}

func probeFS(t *testing.T) fs.FS {
	t.Helper()
	sub, err := fs.Sub(os.DirFS("testdata"), "ok")
	if err != nil {
		t.Fatalf("testdata: %v", err)
	}
	return sub
}

func reset(t *testing.T, dsn string) *pg.Pool {
	t.Helper()
	p, err := pg.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(p.Close)
	if _, err := p.Exec(context.Background(), "DROP TABLE IF EXISTS kit_probe, goose_db_version"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	return p
}

func TestUp_WithoutMigrations_ReturnsErrNoMigrations(t *testing.T) {
	err := migrate.Up(context.Background(), "postgres://unused@127.0.0.1:1/none", fstest.MapFS{})

	if !errors.Is(err, migrate.ErrNoMigrations) {
		t.Fatalf("Up = %v, want ErrNoMigrations", err)
	}
}

func TestUp_WhenRunTwice_AppliesOnce(t *testing.T) {
	dsn := liveDSN(t)
	p := reset(t, dsn)
	if err := migrate.Up(context.Background(), dsn, probeFS(t)); err != nil {
		t.Fatalf("first Up: %v", err)
	}

	err := migrate.Up(context.Background(), dsn, probeFS(t))

	var applied int
	if scanErr := p.QueryRow(context.Background(), "SELECT count(*) FROM goose_db_version WHERE version_id = 1").Scan(&applied); err != nil || scanErr != nil || applied != 1 {
		t.Fatalf("second Up = %v, version rows %d (%v); want nil and 1", err, applied, scanErr)
	}
}

func TestUp_WhenConcurrent_SerialisesUnderAdvisoryLock(t *testing.T) {
	dsn := liveDSN(t)
	reset(t, dsn)
	errs := make([]error, 4)
	var wg sync.WaitGroup

	for i := range errs {
		wg.Go(func() { errs[i] = migrate.Up(context.Background(), dsn, probeFS(t)) })
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatalf("concurrent Up: %v", err)
	}
}

func TestUp_WithClosedPool_LeavesNoMigratorSession(t *testing.T) {
	dsn := liveDSN(t)
	p := reset(t, dsn)
	if err := migrate.Up(context.Background(), dsn, probeFS(t)); err != nil {
		t.Fatalf("Up: %v", err)
	}

	var sessions int
	err := p.QueryRow(context.Background(), "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND application_name = $1", migrate.ApplicationName).Scan(&sessions)

	if err != nil || sessions != 0 {
		t.Fatalf("migrator sessions = %d (%v), want 0", sessions, err)
	}
}
