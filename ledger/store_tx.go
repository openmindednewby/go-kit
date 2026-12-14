package ledger

import (
	"context"
	"math/big"

	"github.com/openmindednewby/go-kit/pg"
)

// PostTx is Post inside the caller's transaction tx; nothing is stored unless the caller commits.
func (s *Store) PostTx(ctx context.Context, tx pg.Tx, j Journal) error {
	if len(j.Entries) == 0 {
		return ErrInvalidJournal
	}
	if err := s.cfg.Allow(j.book()); err != nil {
		return err
	}
	return s.postIn(ctx, tx, j)
}

// ReleaseTx is Release inside the caller's transaction tx; the hold stays open unless the caller commits.
func (s *Store) ReleaseTx(ctx context.Context, tx pg.Tx, holdID string) error {
	h, err := s.allowedHold(ctx, tx, holdID)
	if err != nil {
		return err
	}
	if err := lockPositions(ctx, tx, []position{h.at}); err != nil {
		return err
	}
	return releaseIn(ctx, tx, holdID)
}

// CaptureTx is Capture inside the caller's transaction tx; nothing moves unless the caller commits.
func (s *Store) CaptureTx(ctx context.Context, tx pg.Tx, key, holdID, to string, amount *big.Int) error {
	if amount == nil || amount.Sign() <= 0 {
		return ErrInvalidAmount
	}
	h, err := s.allowedHold(ctx, tx, holdID)
	if err != nil {
		return err
	}
	j, err := captureJournal(key, h, to, amount)
	if err != nil {
		return err
	}
	if err := lockPositions(ctx, tx, []position{h.at}); err != nil {
		return err
	}
	return captureIn(ctx, tx, j, holdID, amount)
}

// SettleTx is Settle inside the caller's transaction tx; the key stays free unless the caller commits.
func (s *Store) SettleTx(ctx context.Context, tx pg.Tx, key string, steps []Step) error {
	digest, err := s.settlementDigest(key, steps)
	if err != nil {
		return err
	}
	fresh, err := claimSettlement(ctx, tx, key, digest)
	if err != nil || !fresh {
		return err
	}
	planned, err := s.planSteps(ctx, tx, steps)
	if err != nil {
		return err
	}
	for _, p := range planned {
		if err := s.applyStep(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}
