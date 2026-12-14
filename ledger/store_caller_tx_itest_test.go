package ledger_test

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
)

var errCallerAbort = errors.New("caller aborted after the ledger call")

func inCallerTx(db *pgtest.DB, commit bool, fn func(context.Context, pg.Tx) error) error {
	ctx := context.Background()
	return db.Pool().InTx(ctx, func(tx pg.Tx) error {
		if err := fn(ctx, tx); err != nil {
			return err
		}
		if !commit {
			return errCallerAbort
		}
		return nil
	})
}

func TestPostTx_WithCallerRollback_StoresNothing(t *testing.T) {
	db, s := store(t)
	j, err := ledger.NewJournal("k1", entry(world, "EUR", -5), entry("user:1", "EUR", 5))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = inCallerTx(db, false, func(ctx context.Context, tx pg.Tx) error { return s.PostTx(ctx, tx, j) })

	if !errors.Is(err, errCallerAbort) || availableOf(t, s, "user:1") != 0 || db.Count(t, "SELECT count(*) FROM ledger.journals") != 0 {
		t.Fatalf("PostTx then abort = %v; want errCallerAbort, 0 available, 0 journals", err)
	}
}

func TestPostTx_WithCallerCommit_StoresJournal(t *testing.T) {
	db, s := store(t)
	j, err := ledger.NewJournal("k1", entry(world, "EUR", -5), entry("user:1", "EUR", 5))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = inCallerTx(db, true, func(ctx context.Context, tx pg.Tx) error { return s.PostTx(ctx, tx, j) })

	if err != nil || availableOf(t, s, "user:1") != 5 {
		t.Fatalf("PostTx then commit = %v with %d available; want nil and 5", err, availableOf(t, s, "user:1"))
	}
}

func TestPostTx_WithRealBookDisabled_ReturnsErrRealBookDisabled(t *testing.T) {
	db, s := store(t)
	j, err := ledger.NewJournal("k1",
		ledger.Entry{Account: world, Asset: "EUR", Book: ledger.BookReal, Amount: big.NewInt(-5)},
		ledger.Entry{Account: "user:1", Asset: "EUR", Book: ledger.BookReal, Amount: big.NewInt(5)})
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = inCallerTx(db, true, func(ctx context.Context, tx pg.Tx) error { return s.PostTx(ctx, tx, j) })

	if !errors.Is(err, ledger.ErrRealBookDisabled) || db.Count(t, "SELECT count(*) FROM ledger.journals") != 0 {
		t.Fatalf("PostTx on the disabled real book = %v; want ErrRealBookDisabled and 0 journals", err)
	}
}

func TestSettleTx_WithCallerRollback_LeavesHoldsOpenAndKeyFree(t *testing.T) {
	db, s := twoHolds(t)
	steps := []ledger.Step{ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(10)), ledger.ReleaseStep("h1")}

	err := inCallerTx(db, false, func(ctx context.Context, tx pg.Tx) error { return s.SettleTx(ctx, tx, "s1", steps) })

	retry := s.Settle(context.Background(), "s1", steps)
	if !errors.Is(err, errCallerAbort) || retry != nil || availableOf(t, s, "user:1") != 70 || availableOf(t, s, "user:2") != 10 {
		t.Fatalf("SettleTx abort = %v, retry = %v, payer %d payee %d; want errCallerAbort, nil, 70, 10",
			err, retry, availableOf(t, s, "user:1"), availableOf(t, s, "user:2"))
	}
}

func TestSettleTx_WithCallerCommit_AppliesEveryStep(t *testing.T) {
	db, s := twoHolds(t)
	steps := []ledger.Step{ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(10)), ledger.ReleaseStep("h1")}

	err := inCallerTx(db, true, func(ctx context.Context, tx pg.Tx) error { return s.SettleTx(ctx, tx, "s1", steps) })

	if err != nil || availableOf(t, s, "user:1") != 70 || availableOf(t, s, "user:2") != 10 {
		t.Fatalf("SettleTx commit = %v, payer %d payee %d; want nil, 70, 10", err, availableOf(t, s, "user:1"), availableOf(t, s, "user:2"))
	}
}

func TestCaptureTx_WithCallerRollback_KeepsHoldWhole(t *testing.T) {
	db, s := twoHolds(t)

	err := inCallerTx(db, false, func(ctx context.Context, tx pg.Tx) error {
		return s.CaptureTx(ctx, tx, "c1", "h1", "user:2", big.NewInt(10))
	})

	if !errors.Is(err, errCallerAbort) || availableOf(t, s, "user:1") != 50 || availableOf(t, s, "user:2") != 0 {
		t.Fatalf("CaptureTx abort = %v, payer %d payee %d; want errCallerAbort, 50, 0", err, availableOf(t, s, "user:1"), availableOf(t, s, "user:2"))
	}
}

func TestReleaseTx_WithCallerCommit_RestoresAvailable(t *testing.T) {
	db, s := twoHolds(t)

	err := inCallerTx(db, true, func(ctx context.Context, tx pg.Tx) error { return s.ReleaseTx(ctx, tx, "h2") })

	if err != nil || availableOf(t, s, "user:1") != 70 {
		t.Fatalf("ReleaseTx commit = %v, available %d; want nil, 70", err, availableOf(t, s, "user:1"))
	}
}

func TestReleaseTx_WithUnknownHold_ReturnsErrUnknownHold(t *testing.T) {
	db, s := twoHolds(t)

	err := inCallerTx(db, true, func(ctx context.Context, tx pg.Tx) error { return s.ReleaseTx(ctx, tx, "nope") })

	if !errors.Is(err, ledger.ErrUnknownHold) {
		t.Fatalf("ReleaseTx unknown = %v; want ErrUnknownHold", err)
	}
}
