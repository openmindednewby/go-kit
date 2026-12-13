package ledger

import (
	"context"
	"fmt"
	"math/big"
	"sort"

	"github.com/openmindednewby/go-kit/pg"
)

type Store struct {
	pool *pg.Pool
	cfg  Config
}

func NewStore(pool *pg.Pool, cfg Config) *Store {
	return &Store{pool: pool, cfg: cfg}
}

// Post stores a journal once per key; debits on non-source accounts never take available below zero.
func (s *Store) Post(ctx context.Context, j Journal) error {
	if len(j.Entries) == 0 {
		return ErrInvalidJournal
	}
	if err := s.cfg.Allow(j.book()); err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(tx pg.Tx) error { return s.postIn(ctx, tx, j) })
}

// Hold reserves amount of the account's available balance; parallel holds on one balance serialize.
func (s *Store) Hold(ctx context.Context, holdID, account, asset string, book Book, amount *big.Int) error {
	if err := s.cfg.Allow(book); err != nil {
		return err
	}
	if amount == nil || amount.Sign() <= 0 {
		return ErrInvalidAmount
	}
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		if err := bindBooks(ctx, tx, []Entry{{Account: account, Book: book}}); err != nil {
			return err
		}
		at := position{account: account, asset: asset}
		if err := lockPositions(ctx, tx, []position{at}); err != nil {
			return err
		}
		available, err := availableIn(ctx, tx, at)
		if err != nil {
			return err
		}
		if available.Cmp(amount) < 0 {
			return ErrInsufficientFunds
		}
		if _, err := tx.Exec(ctx, "INSERT INTO ledger.holds (hold_id, account, asset, book, amount) VALUES ($1, $2, $3, $4, $5::numeric)",
			holdID, account, asset, string(book), amount.String()); err != nil {
			return fmt.Errorf("ledger: insert hold: %w", err)
		}
		return nil
	})
}

// Available returns the entries total minus open holds for one account and asset.
func (s *Store) Available(ctx context.Context, account, asset string) (*big.Int, error) {
	return availableIn(ctx, s.pool, position{account: account, asset: asset})
}

func (s *Store) postIn(ctx context.Context, tx pg.Tx, j Journal) error {
	id, err := insertJournal(ctx, tx, j.Key)
	if err != nil {
		return err
	}
	if id == 0 {
		return matchStored(ctx, tx, j)
	}
	if err := bindBooks(ctx, tx, j.Entries); err != nil {
		return err
	}
	if err := s.checkDebits(ctx, tx, j); err != nil {
		return err
	}
	return insertEntries(ctx, tx, id, j.Entries)
}

func (s *Store) checkDebits(ctx context.Context, tx pg.Tx, j Journal) error {
	deltas := map[position]*big.Int{}
	for _, e := range j.Entries {
		at := position{account: e.Account, asset: e.Asset}
		deltas[at] = new(big.Int).Add(zeroIfNil(deltas[at]), e.Amount)
	}
	debited := make([]position, 0, len(deltas))
	for at, delta := range deltas {
		if delta.Sign() < 0 && !s.cfg.isSource(at.account) {
			debited = append(debited, at)
		}
	}
	if err := lockPositions(ctx, tx, debited); err != nil {
		return err
	}
	for _, at := range debited {
		available, err := availableIn(ctx, tx, at)
		if err != nil {
			return err
		}
		if available.Add(available, deltas[at]).Sign() < 0 {
			return ErrInsufficientFunds
		}
	}
	return nil
}

func lockPositions(ctx context.Context, tx pg.Tx, positions []position) error {
	sort.Slice(positions, func(a, b int) bool {
		if positions[a].account != positions[b].account {
			return positions[a].account < positions[b].account
		}
		return positions[a].asset < positions[b].asset
	})
	for _, at := range positions {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))", at.account, at.asset); err != nil {
			return fmt.Errorf("ledger: lock balance: %w", err)
		}
	}
	return nil
}

func availableIn(ctx context.Context, q pg.Tx, at position) (*big.Int, error) {
	var text string
	err := q.QueryRow(ctx,
		"SELECT ((SELECT COALESCE(sum(amount), 0) FROM ledger.entries WHERE account = $1 AND asset = $2) - "+
			"(SELECT COALESCE(sum(amount - captured), 0) FROM ledger.holds WHERE account = $1 AND asset = $2 AND released_at IS NULL))::text", at.account, at.asset).Scan(&text)
	if err != nil {
		return nil, fmt.Errorf("ledger: read available: %w", err)
	}
	return parseAmount(text)
}

func insertJournal(ctx context.Context, tx pg.Tx, key string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, "WITH inserted AS (INSERT INTO ledger.journals (idem_key) VALUES ($1) ON CONFLICT (idem_key) DO NOTHING RETURNING id) "+
		"SELECT COALESCE((SELECT id FROM inserted), 0)", key).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("ledger: insert journal: %w", err)
	}
	return id, nil
}

func insertEntries(ctx context.Context, tx pg.Tx, journalID int64, entries []Entry) error {
	for _, e := range entries {
		if _, err := tx.Exec(ctx, "INSERT INTO ledger.entries (journal_id, account, asset, book, amount) VALUES ($1, $2, $3, $4, $5::numeric)",
			journalID, e.Account, e.Asset, string(e.Book), e.Amount.String()); err != nil {
			return fmt.Errorf("ledger: insert entry: %w", err)
		}
	}
	return nil
}

func parseAmount(text string) (*big.Int, error) {
	v, ok := new(big.Int).SetString(text, 10)
	if !ok {
		return nil, fmt.Errorf("ledger: amount %q is not an integer", text)
	}
	return v, nil
}
