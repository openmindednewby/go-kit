package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
)

const (
	world      = "world"
	holdAmount = 7
	funded     = 10
	holders    = 50
)

func store(t *testing.T) (*pgtest.DB, *ledger.Store) {
	t.Helper()
	db := pgtest.New(t, ledger.Migrations())
	return db, ledger.NewStore(db.Pool(), ledger.Config{Sources: []string{world}})
}

func post(t *testing.T, s *ledger.Store, key, account string, amount int64) {
	t.Helper()
	j, err := ledger.NewJournal(key, entry(world, "EUR", -amount), entry(account, "EUR", amount))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}
	if err := s.Post(context.Background(), j); err != nil {
		t.Fatalf("Post: %v", err)
	}
}

func TestCommit_WithForcedUnbalancedRows_DeferredConstraintRejects(t *testing.T) {
	db, _ := store(t)
	forced := "BEGIN; INSERT INTO ledger.journals (id, idem_key) VALUES (1, 'forced'); " +
		"INSERT INTO ledger.entries (journal_id, account, asset, book, amount) VALUES (1, 'user:1', 'EUR', 'demo', 100); COMMIT;"

	err := db.ExecAsApp(context.Background(), forced)

	if err == nil || db.Count(t, "SELECT count(*) FROM ledger.entries") != 0 {
		t.Fatalf("forced unbalanced commit err = %v; want rejected with 0 entries stored", err)
	}
}

func TestEntries_InsertOnly(t *testing.T) {
	db, s := store(t)
	post(t, s, "seed", "user:1", 100)
	ctx := context.Background()
	mig, err := pg.Open(ctx, db.MigratorDSN())
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	t.Cleanup(mig.Close)

	appUpdate := db.ExecAsApp(ctx, "UPDATE ledger.entries SET amount = 0")
	appDelete := db.ExecAsApp(ctx, "DELETE FROM ledger.journals")
	_, migUpdate := mig.Exec(ctx, "UPDATE ledger.entries SET amount = 0")

	if appUpdate == nil || appDelete == nil || migUpdate == nil {
		t.Fatalf("app update %v, app delete %v, migrator update %v; want all refused", appUpdate, appDelete, migUpdate)
	}
}

func TestHold_50Parallel_ExactlyFundedSucceed(t *testing.T) {
	_, s := store(t)
	post(t, s, "fund", "user:1", funded*holdAmount)
	var wg sync.WaitGroup
	errs := make([]error, holders)
	for i := range holders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.Hold(context.Background(), fmt.Sprintf("h%d", i), "user:1", "EUR", ledger.BookDemo, big.NewInt(holdAmount))
		}()
	}

	wg.Wait()

	ok, short := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ledger.ErrInsufficientFunds):
			short++
		}
	}
	available, err := s.Available(context.Background(), "user:1", "EUR")
	if ok != funded || short != holders-funded || err != nil || available.Sign() != 0 {
		t.Fatalf("holds ok=%d short=%d available=%v err=%v; want %d ok, %d short, 0 available", ok, short, available, err, funded, holders-funded)
	}
}
