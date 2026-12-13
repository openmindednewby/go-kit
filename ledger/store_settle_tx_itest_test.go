package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"github.com/openmindednewby/go-kit/pgtest"
)

const (
	settlers    = 50
	settleShare = 7
	settleHeld  = 70
)

func twoHolds(t *testing.T) (*pgtest.DB, *ledger.Store) {
	t.Helper()
	db, s := store(t)
	post(t, s, "fund", "user:1", 100)
	for id, amount := range map[string]int64{"h1": 30, "h2": 20} {
		if err := s.Hold(context.Background(), id, "user:1", "EUR", ledger.BookDemo, big.NewInt(amount)); err != nil {
			t.Fatalf("Hold %s: %v", id, err)
		}
	}
	return db, s
}

func feeStep(t *testing.T, key, from string, amount int64) ledger.Step {
	t.Helper()
	j, err := ledger.NewJournal(key, entry(from, "EUR", -amount), entry("fees", "EUR", amount))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}
	return ledger.PostStep(j)
}

func TestSettle_WithCapturesReleaseAndJournal_AppliesEveryStep(t *testing.T) {
	_, s := twoHolds(t)
	steps := []ledger.Step{
		ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(10)),
		ledger.CaptureStep("c2", "h2", "user:2", big.NewInt(5)),
		ledger.ReleaseStep("h1"),
		feeStep(t, "fee1", "user:2", 2),
	}

	err := s.Settle(context.Background(), "s1", steps)

	payer, payee, fees := availableOf(t, s, "user:1"), availableOf(t, s, "user:2"), availableOf(t, s, "fees")
	if err != nil || payer != 70 || payee != 13 || fees != 2 {
		t.Fatalf("Settle = %v, payer %d payee %d fees %d; want nil, 70, 13, 2", err, payer, payee, fees)
	}
}

func TestSettle_WithFailingLastStep_RollsBackEveryEarlierStep(t *testing.T) {
	db, s := twoHolds(t)
	steps := []ledger.Step{
		ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(10)),
		ledger.ReleaseStep("h2"),
		feeStep(t, "fee1", "user:2", 2),
		ledger.CaptureStep("c3", "h1", "user:2", big.NewInt(100)),
	}

	err := s.Settle(context.Background(), "s1", steps)

	journals := db.Count(t, "SELECT count(*) FROM ledger.journals")
	retry := s.Settle(context.Background(), "s1", steps[:3])
	if !errors.Is(err, ledger.ErrCaptureExceedsHold) || journals != 1 || retry != nil || availableOf(t, s, "user:2") != 8 {
		t.Fatalf("Settle = %v with %d journals after, retry %v; want ErrCaptureExceedsHold, 1 journal, retry nil leaving user:2 at 8", err, journals, retry)
	}
}

func TestSettle_WithUnknownHoldAfterJournal_RollsBackJournal(t *testing.T) {
	db, s := twoHolds(t)
	steps := []ledger.Step{feeStep(t, "fee1", "user:1", 5), ledger.ReleaseStep("nope")}

	err := s.Settle(context.Background(), "s1", steps)

	if journals := db.Count(t, "SELECT count(*) FROM ledger.journals"); !errors.Is(err, ledger.ErrUnknownHold) || journals != 1 {
		t.Fatalf("Settle = %v with %d journals; want ErrUnknownHold and 1 journal", err, journals)
	}
}

func TestSettle_WithSameKeyAndSameSteps_ReturnsNilWithoutEffect(t *testing.T) {
	db, s := twoHolds(t)
	steps := []ledger.Step{ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(10)), feeStep(t, "fee1", "user:2", 2)}
	if err := s.Settle(context.Background(), "s1", steps); err != nil {
		t.Fatalf("first Settle: %v", err)
	}

	err := s.Settle(context.Background(), "s1", steps)

	if journals := db.Count(t, "SELECT count(*) FROM ledger.journals"); err != nil || journals != 3 || availableOf(t, s, "user:2") != 8 {
		t.Fatalf("replayed Settle = %v with %d journals; want nil, 3 journals, user:2 at 8", err, journals)
	}
}

func TestSettle_WithSameKeyAndDifferentSteps_ReturnsErrKeyConflict(t *testing.T) {
	_, s := twoHolds(t)
	if err := s.Settle(context.Background(), "s1", []ledger.Step{ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(10))}); err != nil {
		t.Fatalf("first Settle: %v", err)
	}

	err := s.Settle(context.Background(), "s1", []ledger.Step{ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(11))})

	if !errors.Is(err, ledger.ErrKeyConflict) || availableOf(t, s, "user:2") != 10 {
		t.Fatalf("Settle with other steps = %v; want ErrKeyConflict and user:2 still 10", err)
	}
}

func TestSettle_WithRealBookDisabled_ReturnsErrRealBookDisabledAndWritesNothing(t *testing.T) {
	db, s := twoHolds(t)
	j, err := ledger.NewJournal("real1", ledger.Entry{Account: world, Asset: "EUR", Book: ledger.BookReal, Amount: big.NewInt(-5)},
		ledger.Entry{Account: "real:1", Asset: "EUR", Book: ledger.BookReal, Amount: big.NewInt(5)})
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = s.Settle(context.Background(), "s1", []ledger.Step{ledger.CaptureStep("c1", "h1", "user:2", big.NewInt(1)), ledger.PostStep(j)})

	if journals := db.Count(t, "SELECT count(*) FROM ledger.journals"); !errors.Is(err, ledger.ErrRealBookDisabled) || journals != 1 {
		t.Fatalf("Settle with real book = %v with %d journals; want ErrRealBookDisabled and 1 journal", err, journals)
	}
}

func TestSettle_WithoutSteps_ReturnsErrInvalidSettlement(t *testing.T) {
	_, s := twoHolds(t)

	err := s.Settle(context.Background(), "s1", nil)

	if !errors.Is(err, ledger.ErrInvalidSettlement) {
		t.Fatalf("Settle without steps = %v; want ErrInvalidSettlement", err)
	}
}

func TestSettle_With50ParallelSettles_NeverOverdrawsHold(t *testing.T) {
	db, s := store(t)
	post(t, s, "fund", "user:1", 100)
	if err := s.Hold(context.Background(), "h1", "user:1", "EUR", ledger.BookDemo, big.NewInt(settleHeld)); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	var wg sync.WaitGroup
	errs := make([]error, settlers)
	for i := range settlers {
		steps := []ledger.Step{
			ledger.CaptureStep(fmt.Sprintf("c%d", i), "h1", "user:2", big.NewInt(settleShare)),
			feeStep(t, fmt.Sprintf("fee%d", i), "user:2", 1),
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.Settle(context.Background(), fmt.Sprintf("s%d", i), steps)
		}()
	}

	wg.Wait()

	ok, over := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ledger.ErrCaptureExceedsHold):
			over++
		}
	}
	captured := db.Count(t, "SELECT captured::int FROM ledger.holds WHERE hold_id = 'h1'")
	if ok != settleHeld/settleShare || over != settlers-ok || captured != settleHeld || availableOf(t, s, "user:2") != 60 || availableOf(t, s, "fees") != 10 {
		t.Fatalf("settles ok=%d over=%d captured=%d; want %d ok, rest over, captured %d, user:2 60, fees 10", ok, over, captured, settleHeld/settleShare, settleHeld)
	}
}
