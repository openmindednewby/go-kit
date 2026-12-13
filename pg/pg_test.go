package pg_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/openmindednewby/go-kit/pg"
)

const dsnEnv = "GOKIT_TEST_PG_DSN"

var errRollback = errors.New("rollback probe")

func liveDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv(dsnEnv)
	if testing.Short() {
		t.Skipf("pg: live Postgres test needs %s and no -short", dsnEnv)
	}
	if dsn == "" {
		t.Fatalf("pg: %s is empty; the gate starts a Postgres container and sets it", dsnEnv)
	}
	return dsn
}

func open(t *testing.T) *pg.Pool {
	t.Helper()
	p, err := pg.Open(context.Background(), liveDSN(t))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(p.Close)
	return p
}

func count(t *testing.T, p *pg.Pool, table string) int {
	t.Helper()
	var n int
	if err := p.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestOpen_WithUnreachableDSN_ReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	p, err := pg.Open(ctx, "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")

	if err == nil || p != nil {
		t.Fatalf("Open = %v, %v; want nil pool and error", p, err)
	}
}

func TestInTx_WithFuncError_RollsBack(t *testing.T) {
	p := open(t)
	ctx := context.Background()
	if _, err := p.Exec(ctx, "CREATE TABLE IF NOT EXISTS tx_probe (id int)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _, _ = p.Exec(context.Background(), "DROP TABLE IF EXISTS tx_probe") })

	err := p.InTx(ctx, func(tx pg.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO tx_probe VALUES (1)"); err != nil {
			return err
		}
		return errRollback
	})

	if !errors.Is(err, errRollback) || count(t, p, "tx_probe") != 0 {
		t.Fatalf("InTx = %v with %d rows; want errRollback and 0 rows", err, count(t, p, "tx_probe"))
	}
}

func TestInTx_WithoutError_Commits(t *testing.T) {
	p := open(t)
	ctx := context.Background()
	if _, err := p.Exec(ctx, "CREATE TABLE IF NOT EXISTS tx_commit (id int)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _, _ = p.Exec(context.Background(), "DROP TABLE IF EXISTS tx_commit") })

	err := p.InTx(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO tx_commit VALUES (1)")
		return err
	})

	if err != nil || count(t, p, "tx_commit") != 1 {
		t.Fatalf("InTx = %v with %d rows; want nil and 1 row", err, count(t, p, "tx_commit"))
	}
}
