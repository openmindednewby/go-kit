package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"

	"github.com/openmindednewby/go-kit/pg"
)

func bindBooks(ctx context.Context, tx pg.Tx, entries []Entry) error {
	books := map[string]Book{}
	for _, e := range entries {
		books[e.Account] = e.Book
	}
	accounts := make([]string, 0, len(books))
	for account := range books {
		accounts = append(accounts, account)
	}
	sort.Strings(accounts)
	for _, account := range accounts {
		if _, err := tx.Exec(ctx, "INSERT INTO ledger.account_books (account, book) VALUES ($1, $2) ON CONFLICT (account) DO NOTHING",
			account, string(books[account])); err != nil {
			return fmt.Errorf("ledger: bind account book: %w", err)
		}
		var bound string
		if err := tx.QueryRow(ctx, "SELECT book FROM ledger.account_books WHERE account = $1", account).Scan(&bound); err != nil {
			return fmt.Errorf("ledger: read account book: %w", err)
		}
		if Book(bound) != books[account] {
			return ErrMixedBooks
		}
	}
	return nil
}

func matchStored(ctx context.Context, tx pg.Tx, j Journal) error {
	var stored []byte
	err := tx.QueryRow(ctx, "SELECT COALESCE(json_agg(json_build_array(e.account, e.asset, e.book, e.amount::text) ORDER BY e.id), '[]'::json) "+
		"FROM ledger.entries e JOIN ledger.journals j ON j.id = e.journal_id WHERE j.idem_key = $1", j.Key).Scan(&stored)
	if err != nil {
		return fmt.Errorf("ledger: read stored journal: %w", err)
	}
	var rows [][4]string
	if err := json.Unmarshal(stored, &rows); err != nil {
		return fmt.Errorf("ledger: decode stored journal: %w", err)
	}
	if len(rows) != len(j.Entries) {
		return ErrKeyConflict
	}
	for i, e := range j.Entries {
		amount, ok := new(big.Int).SetString(rows[i][3], 10)
		if !ok || rows[i][0] != e.Account || rows[i][1] != e.Asset || Book(rows[i][2]) != e.Book || amount.Cmp(e.Amount) != 0 {
			return ErrKeyConflict
		}
	}
	return nil
}
