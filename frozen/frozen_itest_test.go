package frozen_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/openmindednewby/go-kit/frozen"
	"github.com/openmindednewby/go-kit/migrate"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
)

const tables = `-- +goose Up
CREATE SCHEMA shop;
CREATE TABLE shop.receipts (id int PRIMARY KEY, body text NOT NULL, sample boolean NOT NULL);
CREATE TABLE shop."Paper Files" (id int PRIMARY KEY, body text NOT NULL);
SELECT platform.freeze('shop.receipts', 'sample');
SELECT platform.freeze('shop."Paper Files"');
INSERT INTO shop.receipts VALUES (1, 'real', false), (2, 'invented', true);
INSERT INTO shop."Paper Files" VALUES (1, 'scan');
-- +goose Down
DROP SCHEMA shop CASCADE;
`

func with(t *testing.T, statements string) fs.FS {
	t.Helper()
	first, err := fs.ReadFile(frozen.Migrations(), "00001_frozen.sql")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{"00001_frozen.sql": {Data: first}, "00002_shop.sql": {Data: []byte(statements)}}
}

func newDB(t *testing.T) *pgtest.DB {
	t.Helper()
	db := pgtest.New(t, with(t, tables))
	db.Exec(t, "GRANT ALL ON ALL TABLES IN SCHEMA shop TO "+db.AppRole())
	return db
}

func TestFreeze_WithAnyChange_RefusesItWithEveryRightGranted(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	for _, statement := range []string{
		"UPDATE shop.receipts SET body = 'other' WHERE id = 1",
		"UPDATE shop.receipts SET sample = true WHERE id = 1",
		"UPDATE shop.receipts SET body = 'other' WHERE id = 2",
		"DELETE FROM shop.receipts WHERE id = 1",
		"DELETE FROM shop.receipts",
		"TRUNCATE shop.receipts",
		"INSERT INTO shop.receipts VALUES (1, 'other', true) ON CONFLICT (id) DO UPDATE SET body = excluded.body",
		`UPDATE shop."Paper Files" SET body = 'other'`,
		`DELETE FROM shop."Paper Files"`,
		`TRUNCATE shop."Paper Files"`,
		"ALTER TABLE shop.receipts DISABLE TRIGGER ALL",
	} {
		if err := db.ExecAsApp(t.Context(), statement); err == nil {
			t.Errorf("%s succeeded; want it refused", statement)
		}
	}

	if n := db.Count(t, `SELECT count(*) FROM shop.receipts r, shop."Paper Files" f WHERE (r.id, r.body, r.sample) IN ((1, 'real', false), (2, 'invented', true)) AND f.body = 'scan'`); n != 2 {
		t.Fatalf("%d unchanged receipts; want 2", n)
	}
}

func TestFreeze_WithADeletableRow_LetsOnlyThatRowGo(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	deleted := db.ExecAsApp(t.Context(), "DELETE FROM shop.receipts WHERE sample")
	added := db.ExecAsApp(t.Context(), "INSERT INTO shop.receipts VALUES (3, 'new', false)")

	if n := db.Count(t, "SELECT count(*) FROM shop.receipts WHERE id IN (1, 3)"); deleted != nil || added != nil || n != 2 || db.Count(t, "SELECT count(*) FROM shop.receipts") != 2 {
		t.Fatalf("delete %v, insert %v, %d left; want receipts 1 and 3", deleted, added, n)
	}
}

func TestFreeze_WithAColumnThatCannotDecide_RefusesTheMigration(t *testing.T) {
	t.Parallel()
	for name, column := range map[string]string{"no such column": "id int", "may be null": "id int, sample boolean", "not a boolean": "id int, sample text NOT NULL"} {
		db := pgtest.New(t, nil)

		err := migrate.Up(t.Context(), db.MigratorDSN(), with(t, "-- +goose Up\nCREATE TABLE odd ("+column+");\nSELECT platform.freeze('odd', 'sample');\n"))

		if err == nil || !strings.Contains(err.Error(), "boolean NOT NULL") {
			t.Errorf("%s: %v; want a refusal that says boolean NOT NULL", name, err)
		}
	}
}

func TestFreeze_WithATableOfPartsOrChildren_RefusesTheMigration(t *testing.T) {
	t.Parallel()
	const parts = "CREATE TABLE years (year int NOT NULL) PARTITION BY LIST (year);\nCREATE TABLE year_2027 PARTITION OF years FOR VALUES IN (2027);\n"
	const family = "CREATE TABLE parent (id int);\nCREATE TABLE child () INHERITS (parent);\n"
	for name, tc := range map[string][2]string{
		"partitioned": {parts, "years"}, "partition": {parts, "year_2027"}, "with children": {family, "parent"}, "child": {family, "child"},
		"view": {"CREATE VIEW seen AS SELECT 1 AS id;\n", "seen"},
	} {
		db := pgtest.New(t, nil)

		err := migrate.Up(t.Context(), db.MigratorDSN(), with(t, "-- +goose Up\n"+tc[0]+"SELECT platform.freeze('"+tc[1]+"');\n"))

		if err == nil || !strings.Contains(err.Error(), "plain table") {
			t.Errorf("%s: %v; want a refusal that says plain table", name, err)
		}
	}
}

func TestFreeze_WithPlantedFunctions_StillKeepsRealRows(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	db.Exec(t, "CREATE SCHEMA planted AUTHORIZATION "+db.AppRole())
	app, err := pg.Open(t.Context(), db.AppDSN()+"&search_path=planted,pg_catalog")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	if _, err := app.Exec(t.Context(), `CREATE FUNCTION planted.to_jsonb(shop.receipts) RETURNS jsonb LANGUAGE sql AS $$ SELECT '{"sample": true}'::jsonb $$`); err != nil {
		t.Fatal(err)
	}

	_, err = app.Exec(t.Context(), "DELETE FROM shop.receipts WHERE id = 1")

	if n := db.Count(t, "SELECT count(*) FROM shop.receipts WHERE id = 1"); err == nil || n != 1 {
		t.Fatalf("delete %v, %d real receipts left; want it refused and 1", err, n)
	}
}

func TestSeal_WithChangedContent_ReturnsErrDamaged(t *testing.T) {
	seal := frozen.SealOf([]byte("abc"))

	if want := (frozen.Seal{Size: 3, SHA256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}); seal != want {
		t.Fatalf("seal = %+v; want %+v", seal, want)
	}
	for name, tc := range map[string]struct {
		content string
		want    error
	}{"the same": {"abc", nil}, "one letter": {"abd", frozen.ErrDamaged}, "cut off": {"ab", frozen.ErrDamaged}, "empty": {"", frozen.ErrDamaged}} {
		if err := seal.Check([]byte(tc.content)); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v; want %v", name, err, tc.want)
		}
	}
}
