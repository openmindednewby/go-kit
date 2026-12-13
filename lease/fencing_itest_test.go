package lease_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/openmindednewby/go-kit/lease"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
)

const (
	marketLease = "stream-a"
	ttl         = 30 * time.Second
	writesTable = "-- +goose Up\nCREATE TABLE fenced_writes (writer text NOT NULL);\n-- +goose Down\nDROP TABLE fenced_writes;\n"
)

func newStore(t *testing.T) (*lease.Store, *pgtest.DB) {
	t.Helper()
	leaseSQL, err := fs.ReadFile(lease.Migrations(), "00001_lease.sql")
	if err != nil {
		t.Fatalf("read lease migration: %v", err)
	}
	db := pgtest.New(t, fstest.MapFS{
		"00001_lease.sql":  {Data: leaseSQL},
		"00002_writes.sql": {Data: []byte(writesTable)},
	})
	return lease.NewStore(db.Pool()), db
}

func acquire(t *testing.T, s *lease.Store, holder string) lease.Lease {
	t.Helper()
	l, err := s.Acquire(context.Background(), marketLease, holder, ttl)
	if err != nil {
		t.Fatalf("acquire as %s: %v", holder, err)
	}
	return l
}

func pausePastExpiry(t *testing.T, db *pgtest.DB) {
	t.Helper()
	if _, err := db.Pool().Exec(context.Background(), "UPDATE leases SET expires_at = now() - interval '1 second' WHERE name = $1", marketLease); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
}

func insertAs(writer string) func(pg.Tx) error {
	return func(tx pg.Tx) error {
		_, err := tx.Exec(context.Background(), "INSERT INTO fenced_writes (writer) VALUES ($1)", writer)
		return err
	}
}

func writers(t *testing.T, db *pgtest.DB) string {
	t.Helper()
	rows, err := db.Pool().Query(context.Background(), "SELECT writer FROM fenced_writes ORDER BY writer")
	if err != nil {
		t.Fatalf("read writes: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			t.Fatalf("scan write: %v", err)
		}
		out = append(out, w)
	}
	return strings.Join(out, ",")
}

func TestAcquire_WhenExpiredLeaseIsTakenOver_RaisesEpoch(t *testing.T) {
	store, db := newStore(t)
	first := acquire(t, store, "pod-a")
	pausePastExpiry(t, db)

	second, err := store.Acquire(context.Background(), marketLease, "pod-b", ttl)

	if err != nil || first.Epoch != 1 || second.Epoch != 2 || second.Holder != "pod-b" {
		t.Fatalf("first %+v, second %+v, err %v; want epoch 1 then epoch 2 held by pod-b", first, second, err)
	}
}

func TestAcquire_WithLiveLease_ReturnsErrHeld(t *testing.T) {
	store, _ := newStore(t)
	acquire(t, store, "pod-a")

	_, err := store.Acquire(context.Background(), marketLease, "pod-b", ttl)

	if !errors.Is(err, lease.ErrHeld) {
		t.Fatalf("err = %v; want ErrHeld while pod-a's lease is live", err)
	}
}

func TestFenced_WhenStaleHolderWritesAfterTakeover_ReturnsErrFencedAndWritesNothing(t *testing.T) {
	store, db := newStore(t)
	stale := acquire(t, store, "pod-a")
	pausePastExpiry(t, db)
	current := acquire(t, store, "pod-b")

	staleErr := store.Fenced(context.Background(), stale, insertAs("pod-a"))

	currentErr := store.Fenced(context.Background(), current, insertAs("pod-b"))
	if !errors.Is(staleErr, lease.ErrFenced) || currentErr != nil || writers(t, db) != "pod-b" {
		t.Fatalf("stale err %v, current err %v, writes %q; want ErrFenced for pod-a and only pod-b's write", staleErr, currentErr, writers(t, db))
	}
}

func TestFenced_WhenHolderPausedPastExpiry_ReturnsErrFenced(t *testing.T) {
	store, db := newStore(t)
	paused := acquire(t, store, "pod-a")
	pausePastExpiry(t, db)

	err := store.Fenced(context.Background(), paused, insertAs("pod-a"))

	if !errors.Is(err, lease.ErrFenced) || writers(t, db) != "" {
		t.Fatalf("err %v, writes %q; want ErrFenced and no write after expiry", err, writers(t, db))
	}
}

func TestRenew_WhenNewerEpochHolds_ReturnsErrFenced(t *testing.T) {
	store, db := newStore(t)
	stale := acquire(t, store, "pod-a")
	pausePastExpiry(t, db)
	acquire(t, store, "pod-b")

	err := store.Renew(context.Background(), stale, ttl)

	if !errors.Is(err, lease.ErrFenced) {
		t.Fatalf("err = %v; want ErrFenced when pod-a renews after pod-b took over", err)
	}
}

func TestRelease_WhenHolderReleases_NextAcquireTakesItAtOnce(t *testing.T) {
	store, _ := newStore(t)
	first := acquire(t, store, "pod-a")
	if err := store.Release(context.Background(), first); err != nil {
		t.Fatalf("release: %v", err)
	}

	next, err := store.Acquire(context.Background(), marketLease, "pod-b", ttl)

	if err != nil || next.Epoch != 2 {
		t.Fatalf("next %+v, err %v; want epoch 2 right after release", next, err)
	}
}
