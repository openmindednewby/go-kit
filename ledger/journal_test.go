package ledger_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
)

func entry(account, asset string, amount int64) ledger.Entry {
	return ledger.Entry{Account: account, Asset: asset, Book: ledger.BookDemo, Amount: big.NewInt(amount)}
}

func TestNewJournal_WithOneAssetUnbalanced_ReturnsErrUnbalanced(t *testing.T) {
	entries := []ledger.Entry{
		entry("cash", "EUR", 100), entry("user:1", "EUR", -100),
		entry("cash", "BTC", 5), entry("user:1", "BTC", -4),
	}

	_, err := ledger.NewJournal("k1", entries...)

	if !errors.Is(err, ledger.ErrUnbalanced) {
		t.Fatalf("NewJournal err = %v, want ErrUnbalanced", err)
	}
}

func TestNewJournal_WithEveryAssetSummingToZero_ReturnsJournal(t *testing.T) {
	entries := []ledger.Entry{
		entry("cash", "EUR", 100), entry("user:1", "EUR", -100),
		entry("cash", "BTC", 5), entry("user:1", "BTC", -5),
	}

	j, err := ledger.NewJournal("k2", entries...)

	if err != nil || j.Key != "k2" || len(j.Entries) != 4 {
		t.Fatalf("NewJournal = %+v, %v; want key k2 with 4 entries and no error", j, err)
	}
}
