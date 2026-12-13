package ledger

import (
	"context"
	"math/big"

	"github.com/openmindednewby/go-kit/pg"
)

type Store struct {
	pool *pg.Pool
	cfg  Config
}

func NewStore(pool *pg.Pool, cfg Config) *Store {
	return &Store{pool: pool, cfg: cfg}
}

func (s *Store) Post(ctx context.Context, j Journal) error {
	return ErrNotImplemented
}

func (s *Store) Hold(ctx context.Context, holdID, account, asset string, book Book, amount *big.Int) error {
	return ErrNotImplemented
}

func (s *Store) Available(ctx context.Context, account, asset string) (*big.Int, error) {
	return nil, ErrNotImplemented
}
