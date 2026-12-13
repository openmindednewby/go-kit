package ledger

import (
	"embed"
	"errors"
	"io/fs"
	"math/big"
)

type Book string

const (
	BookDemo Book = "demo"
	BookReal Book = "real"
)

var (
	ErrUnbalanced        = errors.New("ledger: journal does not sum to zero per asset")
	ErrMixedBooks        = errors.New("ledger: journal touches more than one book")
	ErrRealBookDisabled  = errors.New("ledger: real book is disabled")
	ErrInsufficientFunds = errors.New("ledger: insufficient available balance")
	ErrUnknownBook       = errors.New("ledger: unknown book")
	ErrInvalidJournal    = errors.New("ledger: journal needs a key and entries with account, asset and amount")
	ErrInvalidAmount     = errors.New("ledger: amount must be positive")
	ErrKeyConflict       = errors.New("ledger: key already used by a different journal")
	ErrUnknownJournal    = errors.New("ledger: unknown journal key")
	ErrAlreadyReversed   = errors.New("ledger: journal already reversed")
	ErrUnknownHold       = errors.New("ledger: unknown hold")
	ErrDuplicateHold     = errors.New("ledger: hold id already used")
	ErrHoldReleased       = errors.New("ledger: hold already released")
	ErrCaptureExceedsHold = errors.New("ledger: capture exceeds the amount still held")
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Entry struct {
	Account string
	Asset   string
	Book    Book
	Amount  *big.Int
}

type Journal struct {
	Key     string
	Entries []Entry
}

type Config struct {
	EnableRealBook bool
	Sources        []string
}

type Balance struct {
	Total *big.Int
	Held  *big.Int
}

// NewJournal returns a journal whose entries share one book and sum to zero per asset.
func NewJournal(key string, entries ...Entry) (Journal, error) {
	if key == "" || len(entries) == 0 {
		return Journal{}, ErrInvalidJournal
	}
	sums := map[string]*big.Int{}
	copied := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Account == "" || e.Asset == "" || e.Amount == nil {
			return Journal{}, ErrInvalidJournal
		}
		if e.Book != entries[0].Book {
			return Journal{}, ErrMixedBooks
		}
		sums[e.Asset] = new(big.Int).Add(zeroIfNil(sums[e.Asset]), e.Amount)
		copied = append(copied, Entry{Account: e.Account, Asset: e.Asset, Book: e.Book, Amount: new(big.Int).Set(e.Amount)})
	}
	for _, sum := range sums {
		if sum.Sign() != 0 {
			return Journal{}, ErrUnbalanced
		}
	}
	return Journal{Key: key, Entries: copied}, nil
}

// Allow refuses an unknown book and the real book unless EnableRealBook is set.
func (c Config) Allow(b Book) error {
	switch b {
	case BookDemo:
		return nil
	case BookReal:
		if c.EnableRealBook {
			return nil
		}
		return ErrRealBookDisabled
	default:
		return ErrUnknownBook
	}
}

// Migrations returns the goose SQL migrations for the journals, entries and holds tables.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

func (j Journal) book() Book {
	return j.Entries[0].Book
}

func (c Config) isSource(account string) bool {
	for _, s := range c.Sources {
		if s == account {
			return true
		}
	}
	return false
}

func zeroIfNil(v *big.Int) *big.Int {
	if v == nil {
		return new(big.Int)
	}
	return v
}
