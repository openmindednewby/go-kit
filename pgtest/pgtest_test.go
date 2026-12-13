package pgtest_test

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/openmindednewby/go-kit/pgtest"
)

const schema = `-- +goose Up
CREATE SCHEMA probe;
CREATE TABLE probe.items (id int PRIMARY KEY, owner int NOT NULL, label text NOT NULL);
`

type spyTB struct {
	testing.TB
	failed bool
}

func (s *spyTB) Errorf(string, ...any) { s.failed = true }

func (s *spyTB) Error(...any) { s.failed = true }

func migrations() fstest.MapFS {
	return fstest.MapFS{"00001_probe.sql": {Data: []byte(schema)}}
}

func seed(t *testing.T, db *pgtest.DB, rows int) {
	t.Helper()
	db.Exec(t, "INSERT INTO probe.items SELECT g, g % 100, 'item-' || g FROM generate_series(1, $1) g", rows)
	db.Exec(t, "ANALYZE probe.items")
}

func TestNew_WithMigrations_AppRoleWritesRowsButNotSchema(t *testing.T) {
	t.Parallel()
	db := pgtest.New(t, migrations())
	ctx := context.Background()

	insertErr := db.ExecAsApp(ctx, "INSERT INTO probe.items VALUES (1, 7, 'one')")

	if insertErr != nil {
		t.Fatalf("app insert: %v", insertErr)
	}
	if n := db.Count(t, "SELECT count(*) FROM probe.items WHERE owner = $1", 7); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	if err := db.ExecAsApp(ctx, "CREATE TABLE probe.ddl (id int)"); err == nil {
		t.Error("app role ran CREATE TABLE, want permission denied")
	}
	if db.AppRole() == db.MigratorRole() || db.AppDSN() == db.MigratorDSN() {
		t.Errorf("app and migrator share a login: %s", db.AppRole())
	}
}

func TestAssertQueryCount_WithTwoQueries_FailsWhenOneExpected(t *testing.T) {
	t.Parallel()
	db := pgtest.New(t, migrations())
	spy := &spyTB{TB: t}
	twoReads := func() {
		for range 2 {
			if _, err := db.Pool().Exec(context.Background(), "SELECT 1"); err != nil {
				t.Fatalf("select: %v", err)
			}
		}
	}

	db.AssertQueryCount(spy, 1, twoReads)

	if !spy.failed {
		t.Error("AssertQueryCount(1) passed for 2 queries")
	}
	db.AssertQueryCount(t, 2, twoReads)
}

func TestAssertPlan_WithoutIndex_FlagsSeqScan(t *testing.T) {
	t.Parallel()
	db := pgtest.New(t, migrations())
	seed(t, db, 5000)
	spy := &spyTB{TB: t}

	db.AssertPlan(spy, func() { readLabel(t, db, "item-42") })

	if !spy.failed {
		t.Error("AssertPlan passed a Seq Scan on an unindexed column")
	}
}

func TestAssertPlan_WithIndex_Passes(t *testing.T) {
	t.Parallel()
	db := pgtest.New(t, migrations())
	seed(t, db, 5000)
	db.Exec(t, "CREATE INDEX items_label ON probe.items (label)")
	db.Exec(t, "ANALYZE probe.items")
	spy := &spyTB{TB: t}

	db.AssertPlan(spy, func() { readLabel(t, db, "item-42") })

	if spy.failed {
		t.Error("AssertPlan failed an index lookup")
	}
}

func readLabel(t *testing.T, db *pgtest.DB, label string) {
	t.Helper()
	var id int
	if err := db.Pool().QueryRow(context.Background(), "SELECT id FROM probe.items WHERE label = $1", label).Scan(&id); err != nil {
		t.Fatalf("read: %v", err)
	}
}

func TestNew_WithoutPoolUse_HoldsNoAppConnection(t *testing.T) {
	t.Parallel()
	db := pgtest.New(t, nil)

	n := db.Count(t, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1", db.AppRole())

	if n != 0 {
		t.Fatalf("app connections held by pgtest = %d, want 0 until Pool() is used", n)
	}
}
