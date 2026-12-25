package history_test

import (
	"errors"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/history"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
	"github.com/openmindednewby/go-kit/tenant"
)

var (
	scope         = tenant.NewScope("t1")
	doc           = history.Subject{Type: "document", ID: "d1"}
	errCallerFail = errors.New("caller failed")
)

type state struct {
	State string `json:"state"`
}

func newDB(t *testing.T) *pgtest.DB {
	t.Helper()
	return pgtest.New(t, history.Migrations())
}

func change(subject history.Subject, action string) history.Change {
	return history.Change{Subject: subject, Action: action, Actor: "ann"}
}

func appendAll(t *testing.T, db *pgtest.DB, s tenant.Scope, changes ...history.Change) {
	t.Helper()
	for _, c := range changes {
		if err := history.Append(t.Context(), db.Pool(), s, c); err != nil {
			t.Fatalf("append %s: %v", c.Action, err)
		}
	}
}

func read(t *testing.T, db *pgtest.DB, q history.Query) []history.Entry {
	t.Helper()
	entries, err := history.BySubject(t.Context(), db.Pool(), scope, q)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return entries
}

func actions(entries []history.Entry) string {
	out := ""
	for _, e := range entries {
		out += e.Action + " "
	}
	return out
}

func rowCount(t *testing.T, db *pgtest.DB) int {
	t.Helper()
	return db.Count(t, "SELECT count(*) FROM platform.history_entries")
}

func TestAppend_WhenCallerRollsBack_StoresNothing(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	err := db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		if err := history.Append(t.Context(), tx, scope, change(doc, "created")); err != nil {
			return err
		}
		return errCallerFail
	})

	if !errors.Is(err, errCallerFail) || rowCount(t, db) != 0 {
		t.Fatalf("err %v, rows %d; want the caller's error and 0 rows", err, rowCount(t, db))
	}
}

func TestAppend_WhenTheEntryIsRefused_RollsBackTheCallersChange(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	withoutActor := history.Change{Subject: doc, Action: "changed"}
	var appendErr error

	err := db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		if err := history.Append(t.Context(), tx, scope, change(doc, "created")); err != nil {
			return err
		}
		appendErr = history.Append(t.Context(), tx, scope, withoutActor)
		return appendErr
	})

	if appendErr == nil || err == nil || rowCount(t, db) != 0 {
		t.Fatalf("append err %v, transaction err %v, rows %d; want two errors and 0 rows", appendErr, err, rowCount(t, db))
	}
}

func TestAppend_WithOldAndNewValues_ReadsBackWhoWhenAndBothValues(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	before := time.Now().Add(-time.Minute)
	var none *state

	appendAll(t, db, scope,
		history.Change{Subject: doc, Action: "created", Actor: "ann", Old: none, New: state{"draft"}},
		history.Change{Subject: doc, Action: "approved", Actor: "ben", Old: state{"draft"}, New: state{"approved"}})

	got := read(t, db, history.Query{Subject: doc})
	if len(got) != 2 {
		t.Fatalf("entries %d; want 2", len(got))
	}
	approved, created := got[0], got[1]
	if approved.Actor != "ben" || approved.Subject != doc || string(approved.Old) != `{"state": "draft"}` || string(approved.New) != `{"state": "approved"}` {
		t.Errorf("newest %+v; want approved by ben, draft to approved", approved)
	}
	if created.Actor != "ann" || created.Old != nil || created.At.Before(before) || approved.At.Before(created.At) {
		t.Errorf("oldest %+v; want created by ann with no old value and a time of now", created)
	}
}

func TestAppend_WithoutTenant_ReturnsErrMissing(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	err := history.Append(t.Context(), db.Pool(), tenant.Scope{}, change(doc, "created"))

	if !errors.Is(err, tenant.ErrMissing) || rowCount(t, db) != 0 {
		t.Fatalf("err %v, rows %d; want tenant.ErrMissing and 0 rows", err, rowCount(t, db))
	}
}

func TestBySubject_WithOtherSubjectsAndTenants_ReturnsOnlyItsOwnNewestFirst(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	appendAll(t, db, scope, change(doc, "first"), change(history.Subject{Type: "document", ID: "d2"}, "other-id"),
		change(history.Subject{Type: "person", ID: "d1"}, "other-type"), change(doc, "second"))
	appendAll(t, db, tenant.NewScope("t2"), change(doc, "other-tenant"))

	got := actions(read(t, db, history.Query{Subject: doc}))

	if got != "second first " {
		t.Fatalf("entries %q; want second then first", got)
	}
}

func TestBySubject_WithoutTenant_ReturnsErrMissing(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	_, err := history.BySubject(t.Context(), db.Pool(), tenant.Scope{}, history.Query{Subject: doc})

	if !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("err %v; want tenant.ErrMissing", err)
	}
}

func TestBySubject_WithLimitAndBefore_ReturnsTheNextOlderPage(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	appendAll(t, db, scope, change(doc, "one"), change(doc, "two"), change(doc, "three"))
	newest := read(t, db, history.Query{Subject: doc, Limit: 2})

	older := read(t, db, history.Query{Subject: doc, Limit: 2, Before: newest[len(newest)-1].ID})

	if actions(newest) != "three two " || actions(older) != "one " {
		t.Fatalf("pages %q and %q; want three two, then one", actions(newest), actions(older))
	}
}

func TestBySubject_WithManyRows_ReadsThroughTheIndex(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	db.Exec(t, "INSERT INTO platform.history_entries (tenant_id, subject_type, subject_id, action, actor) SELECT 't1', 'document', 'd' || g % 500, 'changed', 'ann' FROM generate_series(1, 5000) g")
	db.Exec(t, "ANALYZE platform.history_entries")

	db.AssertPlan(t, func() { read(t, db, history.Query{Subject: doc}) })
}

func TestMigrations_WithTheAppRole_AllowInsertButNoChangeOrDelete(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	appendAll(t, db, scope, change(doc, "created"))

	for _, statement := range []string{
		"UPDATE platform.history_entries SET actor = 'someone else'",
		"DELETE FROM platform.history_entries",
		"TRUNCATE platform.history_entries",
		"INSERT INTO platform.history_entries (id, tenant_id, subject_type, subject_id, action, actor) OVERRIDING SYSTEM VALUE " +
			"SELECT id, tenant_id, subject_type, subject_id, action, actor FROM platform.history_entries ON CONFLICT (id) DO UPDATE SET actor = 'someone else'",
		"ALTER TABLE platform.history_entries DISABLE TRIGGER ALL",
	} {
		if err := db.ExecAsApp(t.Context(), statement); err == nil {
			t.Errorf("%s succeeded as the app role; want it refused", statement)
		}
	}

	if got := read(t, db, history.Query{Subject: doc}); len(got) != 1 || got[0].Actor != "ann" {
		t.Fatalf("entries %+v; want the one entry by ann unchanged", got)
	}
}

func TestMigrations_WithRightsGrantedLater_StillRefuseChangeAndDelete(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	appendAll(t, db, scope, change(doc, "created"))
	db.Exec(t, "GRANT ALL ON platform.history_entries TO "+db.AppRole())

	for _, statement := range []string{
		"UPDATE platform.history_entries SET actor = 'someone else'",
		"DELETE FROM platform.history_entries",
		"TRUNCATE platform.history_entries",
	} {
		if err := db.ExecAsApp(t.Context(), statement); err == nil {
			t.Errorf("%s succeeded after a later grant; want it refused", statement)
		}
	}

	if rowCount(t, db) != 1 {
		t.Fatalf("rows %d; want 1", rowCount(t, db))
	}
}
