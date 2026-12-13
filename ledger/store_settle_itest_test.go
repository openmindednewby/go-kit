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

const capturers = 50

func heldStore(t *testing.T, fund, held int64) *ledger.Store {
	t.Helper()
	_, s := store(t)
	post(t, s, "fund", "user:1", fund)
	if err := s.Hold(context.Background(), "h1", "user:1", "EUR", ledger.BookDemo, big.NewInt(held)); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	return s
}

func availableOf(t *testing.T, s *ledger.Store, account string) int64 {
	t.Helper()
	v, err := s.Available(context.Background(), account, "EUR")
	if err != nil {
		t.Fatalf("Available: %v", err)
	}
	return v.Int64()
}

func TestRelease_WithOpenHold_RestoresAvailable(t *testing.T) {
	s := heldStore(t, 10, 7)

	err := s.Release(context.Background(), "h1")

	if got := availableOf(t, s, "user:1"); err != nil || got != 10 {
		t.Fatalf("Release = %v, available %d; want nil and 10", err, got)
	}
}

func TestRelease_WithReleasedHold_ReturnsNilWithoutEffect(t *testing.T) {
	s := heldStore(t, 10, 7)
	if err := s.Release(context.Background(), "h1"); err != nil {
		t.Fatalf("first Release: %v", err)
	}

	err := s.Release(context.Background(), "h1")

	if got := availableOf(t, s, "user:1"); err != nil || got != 10 {
		t.Fatalf("second Release = %v, available %d; want nil and 10", err, got)
	}
}

func TestRelease_WithUnknownHold_ReturnsErrUnknownHold(t *testing.T) {
	s := heldStore(t, 10, 7)

	err := s.Release(context.Background(), "nope")

	if !errors.Is(err, ledger.ErrUnknownHold) {
		t.Fatalf("Release of unknown hold = %v; want ErrUnknownHold", err)
	}
}

func TestCapture_WithPartialAmount_MovesAmountAndKeepsRemainderHeld(t *testing.T) {
	s := heldStore(t, 10, 7)

	err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(3))

	payer, payee := availableOf(t, s, "user:1"), availableOf(t, s, "user:2")
	releaseErr := s.Release(context.Background(), "h1")
	if err != nil || payer != 3 || payee != 3 || releaseErr != nil || availableOf(t, s, "user:1") != 7 {
		t.Fatalf("Capture = %v, payer %d payee %d, release %v; want nil, 3, 3, then payer 7", err, payer, payee, releaseErr)
	}
}

func TestCapture_WithAmountOverRemaining_ReturnsErrCaptureExceedsHold(t *testing.T) {
	s := heldStore(t, 10, 7)
	if err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(5)); err != nil {
		t.Fatalf("first Capture: %v", err)
	}

	err := s.Capture(context.Background(), "c2", "h1", "user:2", big.NewInt(3))

	if !errors.Is(err, ledger.ErrCaptureExceedsHold) || availableOf(t, s, "user:2") != 5 {
		t.Fatalf("Capture 3 of remaining 2 = %v, payee %d; want ErrCaptureExceedsHold and 5", err, availableOf(t, s, "user:2"))
	}
}

func TestCapture_WithReplayedKey_ReturnsNilWithoutEffect(t *testing.T) {
	s := heldStore(t, 10, 7)
	if err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(3)); err != nil {
		t.Fatalf("first Capture: %v", err)
	}

	err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(3))

	if err != nil || availableOf(t, s, "user:2") != 3 || availableOf(t, s, "user:1") != 3 {
		t.Fatalf("replayed Capture = %v, payee %d payer %d; want nil, 3, 3", err, availableOf(t, s, "user:2"), availableOf(t, s, "user:1"))
	}
}

func TestCapture_WithReusedKeyAndOtherAmount_ReturnsErrKeyConflict(t *testing.T) {
	s := heldStore(t, 10, 7)
	if err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(3)); err != nil {
		t.Fatalf("first Capture: %v", err)
	}

	err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(2))

	if !errors.Is(err, ledger.ErrKeyConflict) {
		t.Fatalf("Capture reusing key c1 with amount 2 = %v; want ErrKeyConflict", err)
	}
}

func TestCapture_WithReleasedHold_ReturnsErrHoldReleased(t *testing.T) {
	s := heldStore(t, 10, 7)
	if err := s.Release(context.Background(), "h1"); err != nil {
		t.Fatalf("Release: %v", err)
	}

	err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(3))

	if !errors.Is(err, ledger.ErrHoldReleased) || availableOf(t, s, "user:2") != 0 {
		t.Fatalf("Capture on released hold = %v; want ErrHoldReleased and payee 0", err)
	}
}

func TestCapture_WithNonPositiveAmount_ReturnsErrInvalidAmount(t *testing.T) {
	s := heldStore(t, 10, 7)

	err := s.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(0))

	if !errors.Is(err, ledger.ErrInvalidAmount) {
		t.Fatalf("Capture of 0 = %v; want ErrInvalidAmount", err)
	}
}

func TestSettle_WithRealBookDisabled_ReturnsErrRealBookDisabled(t *testing.T) {
	db := pgtest.New(t, ledger.Migrations())
	enabled := ledger.NewStore(db.Pool(), ledger.Config{EnableRealBook: true, Sources: []string{realSource}})
	fund, err := ledger.NewJournal("fund-real", booked(realSource, ledger.BookReal, -10), booked("user:1", ledger.BookReal, 10))
	if err != nil || enabled.Post(context.Background(), fund) != nil {
		t.Fatalf("fund real book: %v", err)
	}
	if err := enabled.Hold(context.Background(), "h1", "user:1", "EUR", ledger.BookReal, big.NewInt(5)); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	disabled := ledger.NewStore(db.Pool(), ledger.Config{Sources: []string{realSource}})

	releaseErr := disabled.Release(context.Background(), "h1")
	captureErr := disabled.Capture(context.Background(), "c1", "h1", "user:2", big.NewInt(1))

	if !errors.Is(releaseErr, ledger.ErrRealBookDisabled) || !errors.Is(captureErr, ledger.ErrRealBookDisabled) {
		t.Fatalf("release %v, capture %v on real hold with real book off; want ErrRealBookDisabled for both", releaseErr, captureErr)
	}
}

func TestCapture_With50ParallelCaptures_NeverExceedsHeld(t *testing.T) {
	s := heldStore(t, funded, funded)
	var wg sync.WaitGroup
	errs := make([]error, capturers)
	for i := range capturers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.Capture(context.Background(), fmt.Sprintf("c%d", i), "h1", "user:2", big.NewInt(1))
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
	if ok != funded || over != capturers-funded || availableOf(t, s, "user:2") != funded || availableOf(t, s, "user:1") != 0 {
		t.Fatalf("captures ok=%d over=%d; want %d ok, %d over, payee %d, payer 0", ok, over, funded, capturers-funded, funded)
	}
}
