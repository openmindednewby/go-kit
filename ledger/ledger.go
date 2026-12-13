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
	ErrNotImplemented    = errors.New("ledger: not implemented")
	ErrUnbalanced        = errors.New("ledger: journal does not sum to zero per asset")
	ErrMixedBooks        = errors.New("ledger: journal touches more than one book")
	ErrRealBookDisabled  = errors.New("ledger: real book is disabled")
	ErrInsufficientFunds = errors.New("ledger: insufficient available balance")
)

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

func NewJournal(key string, entries ...Entry) (Journal, error) {
	return Journal{}, ErrNotImplemented
}

func (c Config) Allow(b Book) error {
	return ErrNotImplemented
}

func Migrations() fs.FS {
	return embed.FS{}
}
