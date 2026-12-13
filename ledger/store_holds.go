package ledger

import (
	"context"
	"fmt"
	"math/big"

	"github.com/openmindednewby/go-kit/pg"
)

type heldPosition struct {
	at   position
	book Book
}

// Release frees what is left of a hold without moving money; releasing a released hold changes nothing.
func (s *Store) Release(ctx context.Context, holdID string) error {
	h, err := s.allowedHold(ctx, s.pool, holdID)
	if err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		if err := lockPositions(ctx, tx, []position{h.at}); err != nil {
			return err
		}
		return releaseIn(ctx, tx, holdID)
	})
}

// Capture posts amount of a hold to another account under key; a replayed key with the same capture changes nothing.
func (s *Store) Capture(ctx context.Context, key, holdID, to string, amount *big.Int) error {
	if amount == nil || amount.Sign() <= 0 {
		return ErrInvalidAmount
	}
	h, err := s.allowedHold(ctx, s.pool, holdID)
	if err != nil {
		return err
	}
	j, err := captureJournal(key, h, to, amount)
	if err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		if err := lockPositions(ctx, tx, []position{h.at}); err != nil {
			return err
		}
		return captureIn(ctx, tx, j, holdID, amount)
	})
}

func captureJournal(key string, h heldPosition, to string, amount *big.Int) (Journal, error) {
	return NewJournal(key,
		Entry{Account: h.at.account, Asset: h.at.asset, Book: h.book, Amount: new(big.Int).Neg(amount)},
		Entry{Account: to, Asset: h.at.asset, Book: h.book, Amount: amount})
}

func captureIn(ctx context.Context, tx pg.Tx, j Journal, holdID string, amount *big.Int) error {
	id, err := insertJournal(ctx, tx, j.Key)
	if err != nil {
		return err
	}
	if id == 0 {
		return matchStored(ctx, tx, j)
	}
	if err := checkCapturable(ctx, tx, holdID, amount); err != nil {
		return err
	}
	if err := bindBooks(ctx, tx, j.Entries); err != nil {
		return err
	}
	if err := insertEntries(ctx, tx, id, j.Entries); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE ledger.holds SET captured = captured + $2::numeric WHERE hold_id = $1", holdID, amount.String()); err != nil {
		return fmt.Errorf("ledger: capture hold: %w", err)
	}
	return nil
}

func releaseIn(ctx context.Context, tx pg.Tx, holdID string) error {
	if _, err := tx.Exec(ctx, "UPDATE ledger.holds SET released_at = now() WHERE hold_id = $1 AND released_at IS NULL", holdID); err != nil {
		return fmt.Errorf("ledger: release hold: %w", err)
	}
	return nil
}

func (s *Store) allowedHold(ctx context.Context, q pg.Tx, holdID string) (heldPosition, error) {
	var h heldPosition
	var found int
	var book string
	err := q.QueryRow(ctx, "SELECT count(*), COALESCE(max(account), ''), COALESCE(max(asset), ''), COALESCE(max(book), '') "+
		"FROM ledger.holds WHERE hold_id = $1", holdID).Scan(&found, &h.at.account, &h.at.asset, &book)
	if err != nil {
		return heldPosition{}, fmt.Errorf("ledger: read hold: %w", err)
	}
	if found == 0 {
		return heldPosition{}, ErrUnknownHold
	}
	h.book = Book(book)
	if err := s.cfg.Allow(h.book); err != nil {
		return heldPosition{}, err
	}
	return h, nil
}

func checkCapturable(ctx context.Context, tx pg.Tx, holdID string, amount *big.Int) error {
	var remaining string
	var released bool
	err := tx.QueryRow(ctx, "SELECT (amount - captured)::text, released_at IS NOT NULL FROM ledger.holds WHERE hold_id = $1 FOR UPDATE", holdID).
		Scan(&remaining, &released)
	if err != nil {
		return fmt.Errorf("ledger: lock hold: %w", err)
	}
	if released {
		return ErrHoldReleased
	}
	left, err := parseAmount(remaining)
	if err != nil {
		return err
	}
	if left.Cmp(amount) < 0 {
		return ErrCaptureExceedsHold
	}
	return nil
}
