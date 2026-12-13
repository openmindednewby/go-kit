package pgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"testing"

	"github.com/openmindednewby/go-kit/pg"
)

type names struct {
	db     string
	mig    string
	app    string
	phrase string
}

func newNames() names {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	s := hex.EncodeToString(b)
	return names{db: "pgtest_" + s, mig: "pgtest_mig_" + s, app: "pgtest_app_" + s, phrase: "p" + s}
}

func (d *DB) provision(ctx context.Context, t testing.TB, serverDSN string) {
	t.Helper()
	server, err := pg.Open(ctx, serverDSN)
	if err != nil {
		t.Fatalf("pgtest: open server: %v", err)
	}
	n := d.names
	t.Cleanup(func() { drop(t, server, n) })
	execAll(ctx, t, server,
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", n.mig, n.phrase),
		fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", n.app, n.phrase),
		fmt.Sprintf("CREATE DATABASE %s OWNER %s", n.db, n.mig))
	d.admin, err = pg.Open(ctx, dsnFor(t, serverDSN, nil, n.db))
	if err != nil {
		t.Fatalf("pgtest: open admin: %v", err)
	}
	t.Cleanup(d.admin.Close)
	execAll(ctx, t, d.admin,
		fmt.Sprintf("ALTER DEFAULT PRIVILEGES FOR ROLE %s GRANT USAGE ON SCHEMAS TO %s", n.mig, n.app),
		fmt.Sprintf("ALTER DEFAULT PRIVILEGES FOR ROLE %s GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %s", n.mig, n.app),
		fmt.Sprintf("ALTER DEFAULT PRIVILEGES FOR ROLE %s GRANT USAGE, SELECT ON SEQUENCES TO %s", n.mig, n.app))
	d.migDSN = dsnFor(t, serverDSN, url.UserPassword(n.mig, n.phrase), n.db)
	d.appDSN = dsnFor(t, serverDSN, url.UserPassword(n.app, n.phrase), n.db)
}

func execAll(ctx context.Context, t testing.TB, pool *pg.Pool, statements ...string) {
	t.Helper()
	for _, s := range statements {
		if _, err := pool.Exec(ctx, s); err != nil {
			t.Fatalf("pgtest: %q: %v", s, err)
		}
	}
}

func drop(t testing.TB, server *pg.Pool, n names) {
	defer server.Close()
	ctx := context.Background()
	for _, s := range []string{
		"DROP DATABASE IF EXISTS " + n.db + " WITH (FORCE)",
		"DROP ROLE IF EXISTS " + n.mig,
		"DROP ROLE IF EXISTS " + n.app,
	} {
		if _, err := server.Exec(ctx, s); err != nil {
			t.Errorf("pgtest: cleanup %q: %v", s, err)
		}
	}
}

func dsnFor(t testing.TB, serverDSN string, login *url.Userinfo, db string) string {
	t.Helper()
	u, err := url.Parse(serverDSN)
	if err != nil {
		t.Fatalf("pgtest: %s is not a URL: %v", DSNEnv, err)
	}
	if login != nil {
		u.User = login
	}
	u.Path = "/" + db
	return u.String()
}
