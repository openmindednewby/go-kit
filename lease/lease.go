package lease

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/openmindednewby/go-kit/pg"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	ErrHeld   = errors.New("lease: held by a live holder")
	ErrFenced = errors.New("lease: fenced, the epoch is expired or a newer holder took over")
)

// Lease is one holder's claim on a named lease; Epoch is the fencing token every guarded write checks.
type Lease struct {
	Name   string
	Holder string
	Epoch  int64
}

type Store struct {
	pool *pg.Pool
}

func NewStore(pool *pg.Pool) *Store {
	return &Store{pool: pool}
}

// Migrations returns the goose SQL migration for the leases table.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Acquire takes the named lease for holder when it is new, released or expired by database time, raising its epoch; a live lease returns ErrHeld.
func (s *Store) Acquire(ctx context.Context, name, holder string, ttl time.Duration) (Lease, error) {
	l := Lease{Name: name, Holder: holder}
	err := s.pool.QueryRow(ctx, "INSERT INTO leases (name, holder, epoch, expires_at) VALUES ($1, $2, 1, now() + make_interval(secs => $3)) "+
		"ON CONFLICT (name) DO UPDATE SET holder = EXCLUDED.holder, epoch = leases.epoch + 1, expires_at = EXCLUDED.expires_at "+
		"WHERE leases.expires_at <= now() RETURNING epoch", name, holder, ttl.Seconds()).Scan(&l.Epoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lease{}, ErrHeld
	}
	if err != nil {
		return Lease{}, fmt.Errorf("lease: acquire %s: %w", name, err)
	}
	return l, nil
}

// Renew extends a live lease by ttl from database time; ErrFenced when it expired or a newer epoch took over.
func (s *Store) Renew(ctx context.Context, l Lease, ttl time.Duration) error {
	tag, err := s.pool.Exec(ctx, "UPDATE leases SET expires_at = now() + make_interval(secs => $3) WHERE name = $1 AND epoch = $2 AND expires_at > now()",
		l.Name, l.Epoch, ttl.Seconds())
	if err != nil {
		return fmt.Errorf("lease: renew %s: %w", l.Name, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrFenced
	}
	return nil
}

// Release expires the lease at once so the next Acquire takes it; a stale epoch releases nothing.
func (s *Store) Release(ctx context.Context, l Lease) error {
	if _, err := s.pool.Exec(ctx, "UPDATE leases SET expires_at = '-infinity' WHERE name = $1 AND epoch = $2", l.Name, l.Epoch); err != nil {
		return fmt.Errorf("lease: release %s: %w", l.Name, err)
	}
	return nil
}

// Fenced runs write in one transaction only while l is the current, unexpired epoch; otherwise it returns ErrFenced and writes nothing.
func (s *Store) Fenced(ctx context.Context, l Lease, write func(pg.Tx) error) error {
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		if err := Check(ctx, tx, l); err != nil {
			return err
		}
		return write(tx)
	})
}

// Check share-locks the lease row until tx ends, so no takeover commits mid-write, and returns ErrFenced unless l is the current, unexpired epoch.
func Check(ctx context.Context, tx pg.Tx, l Lease) error {
	var one int
	err := tx.QueryRow(ctx, "SELECT 1 FROM leases WHERE name = $1 AND epoch = $2 AND expires_at > now() FOR SHARE", l.Name, l.Epoch).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrFenced
	}
	if err != nil {
		return fmt.Errorf("lease: check %s: %w", l.Name, err)
	}
	return nil
}
