package ledger_test

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"github.com/openmindednewby/go-kit/pgtest"
)

const (
	demoSource = "world:demo"
	realSource = "world:real"
)

func twoBookStore(t *testing.T) *ledger.Store {
	t.Helper()
	db := pgtest.New(t, ledger.Migrations())
	s := ledger.NewStore(db.Pool(), ledger.Config{EnableRealBook: true, Sources: []string{demoSource, realSource}})
	fund, err := ledger.NewJournal("fund-demo", booked(demoSource, ledger.BookDemo, -10), booked("user:1", ledger.BookDemo, 10))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}
	if err := s.Post(context.Background(), fund); err != nil {
		t.Fatalf("Post: %v", err)
	}
	return s
}

func booked(account string, book ledger.Book, amount int64) ledger.Entry {
	return ledger.Entry{Account: account, Asset: "EUR", Book: book, Amount: big.NewInt(amount)}
}

func TestPost_WithReusedKeyAndOtherEntries_ReturnsErrKeyConflict(t *testing.T) {
	_, s := store(t)
	post(t, s, "k1", "user:1", 10)
	other, err := ledger.NewJournal("k1", entry(world, "EUR", -20), entry("user:1", "EUR", 20))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = s.Post(context.Background(), other)

	if !errors.Is(err, ledger.ErrKeyConflict) {
		t.Fatalf("Post with reused key k1 and other entries = %v; want ErrKeyConflict", err)
	}
}

func TestPost_WithReusedKeyAndSameEntries_ReturnsNilWithoutEffect(t *testing.T) {
	_, s := store(t)
	post(t, s, "k1", "user:1", 10)
	same, err := ledger.NewJournal("k1", entry(world, "EUR", -10), entry("user:1", "EUR", 10))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = s.Post(context.Background(), same)

	available, readErr := s.Available(context.Background(), "user:1", "EUR")
	if err != nil || readErr != nil || available.Int64() != 10 {
		t.Fatalf("replay = %v, available %v (%v); want nil and 10", err, available, readErr)
	}
}

func TestPost_WithAccountAlreadyInOtherBook_ReturnsErrMixedBooks(t *testing.T) {
	s := twoBookStore(t)
	real, err := ledger.NewJournal("fund-real", booked(realSource, ledger.BookReal, -5), booked("user:1", ledger.BookReal, 5))
	if err != nil {
		t.Fatalf("NewJournal: %v", err)
	}

	err = s.Post(context.Background(), real)

	if !errors.Is(err, ledger.ErrMixedBooks) {
		t.Fatalf("real-book post on demo account user:1 = %v; want ErrMixedBooks", err)
	}
}

func TestHold_WithAccountInOtherBook_ReturnsErrMixedBooks(t *testing.T) {
	s := twoBookStore(t)

	err := s.Hold(context.Background(), "h1", "user:1", "EUR", ledger.BookReal, big.NewInt(5))

	if !errors.Is(err, ledger.ErrMixedBooks) {
		t.Fatalf("real-book hold on demo account user:1 = %v; want ErrMixedBooks", err)
	}
}
