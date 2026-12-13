package ledger_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
)

func fundedState(t *testing.T, account string, amount int64) *ledger.State {
	t.Helper()
	s := ledger.NewState(ledger.Config{Sources: []string{world}})
	j, err := ledger.NewJournal("fund", entry(world, "EUR", -amount), entry(account, "EUR", amount))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}
	if err := s.Post(j); err != nil {
		t.Fatalf("Post: %v", err)
	}
	return s
}

func TestHold_WithIDOfCapturedHold_ReturnsErrDuplicateHold(t *testing.T) {
	s := fundedState(t, "user:1", 10)
	if err := s.Hold("h1", "user:1", "EUR", ledger.BookDemo, big.NewInt(4)); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if err := s.Capture("h1", "user:2"); err != nil {
		t.Fatalf("Capture: %v", err)
	}

	err := s.Hold("h1", "user:1", "EUR", ledger.BookDemo, big.NewInt(4))

	if !errors.Is(err, ledger.ErrDuplicateHold) {
		t.Fatalf("Hold with a captured hold id = %v; want ErrDuplicateHold", err)
	}
}

func TestCapture_WithCaptureKeyAlreadyPosted_ReturnsErrKeyConflictAndKeepsHold(t *testing.T) {
	s := fundedState(t, "user:1", 10)
	earlier, err := ledger.NewJournal("capture:h1", entry("user:1", "EUR", -4), entry("user:2", "EUR", 4))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}
	if err := s.Post(earlier); err != nil {
		t.Fatalf("Post: %v", err)
	}
	if err := s.Hold("h1", "user:1", "EUR", ledger.BookDemo, big.NewInt(4)); err != nil {
		t.Fatalf("Hold: %v", err)
	}

	err = s.Capture("h1", "user:2")

	if held := s.Balance("user:1", "EUR").Held; !errors.Is(err, ledger.ErrKeyConflict) || held.Int64() != 4 {
		t.Fatalf("Capture = %v, held %v; want ErrKeyConflict and the hold of 4 kept", err, held)
	}
}
