package ledger_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
)

func TestNewJournal_WithDemoAndRealEntries_ReturnsErrMixedBooks(t *testing.T) {
	demo := ledger.Entry{Account: "cash", Asset: "EUR", Book: ledger.BookDemo, Amount: big.NewInt(10)}
	real := ledger.Entry{Account: "user:1", Asset: "EUR", Book: ledger.BookReal, Amount: big.NewInt(-10)}

	_, err := ledger.NewJournal("mixed", demo, real)

	if !errors.Is(err, ledger.ErrMixedBooks) {
		t.Fatalf("NewJournal err = %v, want ErrMixedBooks", err)
	}
}

func TestAllow_WithRealBookDisabled_ReturnsErrRealBookDisabled(t *testing.T) {
	cfg := ledger.Config{EnableRealBook: false}

	err := cfg.Allow(ledger.BookReal)

	if !errors.Is(err, ledger.ErrRealBookDisabled) {
		t.Fatalf("Allow(real) = %v, want ErrRealBookDisabled", err)
	}
}

func TestAllow_WithDemoBook_ReturnsNil(t *testing.T) {
	cfg := ledger.Config{EnableRealBook: false}

	err := cfg.Allow(ledger.BookDemo)

	if err != nil {
		t.Fatalf("Allow(demo) = %v, want nil", err)
	}
}
