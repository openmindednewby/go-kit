package seqlog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/openmindednewby/go-kit/lease"
	"github.com/openmindednewby/go-kit/pg"
)

const (
	pageSize      = 512
	msgIDUnique   = "seqlog_entries_stream_msg_id_key"
	uniqueViolate = "23505"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	ErrGap             = errors.New("seqlog: sequence gap")
	ErrDuplicate       = errors.New("seqlog: message id already appended")
	ErrCorruptSnapshot = errors.New("seqlog: snapshot state does not match its state_hash")
)

// Entry is one sequenced message; Epoch is filled on replay from the fencing epoch it was appended under.
type Entry struct {
	Seq     int64
	MsgID   string
	Payload []byte
	Epoch   int64
}

// Snapshot is the state after applying every entry up to Seq; StateHash is the sha256 of State, set on save.
type Snapshot struct {
	Seq       int64
	State     []byte
	StateHash []byte
}

type Log struct {
	pool *pg.Pool
}

func New(pool *pg.Pool) *Log {
	return &Log{pool: pool}
}

// Migrations returns the goose SQL migration for the entry and snapshot tables; apply lease.Migrations too.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Append writes entries in one transaction under fence; the first Seq must follow the stream's last by one, each next by one.
func (l *Log) Append(ctx context.Context, fence lease.Lease, stream string, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	seqs, ids, payloads := columns(entries)
	err := l.pool.InTx(ctx, func(tx pg.Tx) error {
		if err := lease.Check(ctx, tx, fence); err != nil {
			return err
		}
		var last int64
		if err := tx.QueryRow(ctx, "SELECT COALESCE(max(seq), 0) FROM seqlog_entries WHERE stream = $1", stream).Scan(&last); err != nil {
			return fmt.Errorf("seqlog: read last seq of %s: %w", stream, err)
		}
		if err := contiguous(last, seqs); err != nil {
			return fmt.Errorf("%w: stream %s ends at %d", err, stream, last)
		}
		_, err := tx.Exec(ctx, "INSERT INTO seqlog_entries (stream, seq, epoch, msg_id, payload) "+
			"SELECT $1, u.seq, $2, u.msg_id, u.payload FROM unnest($3::bigint[], $4::text[], $5::bytea[]) AS u(seq, msg_id, payload)",
			stream, fence.Epoch, seqs, ids, payloads)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolate && pgErr.ConstraintName == msgIDUnique {
		return fmt.Errorf("%w: stream %s: %s", ErrDuplicate, stream, pgErr.Detail)
	}
	if err != nil && !errors.Is(err, lease.ErrFenced) && !errors.Is(err, ErrGap) {
		return fmt.Errorf("seqlog: append to %s: %w", stream, err)
	}
	return err
}

// SaveSnapshot stores snap.State with its sha256 state_hash under fence; a snapshot already stored at that Seq is kept.
func (l *Log) SaveSnapshot(ctx context.Context, fence lease.Lease, stream string, snap Snapshot) error {
	hash := sha256.Sum256(snap.State)
	return l.pool.InTx(ctx, func(tx pg.Tx) error {
		if err := lease.Check(ctx, tx, fence); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO seqlog_snapshots (stream, seq, epoch, state, state_hash) VALUES ($1, $2, $3, $4, $5) "+
			"ON CONFLICT (stream, seq) DO NOTHING", stream, snap.Seq, fence.Epoch, snap.State, hash[:]); err != nil {
			return fmt.Errorf("seqlog: save snapshot %s@%d: %w", stream, snap.Seq, err)
		}
		return nil
	})
}

// Latest returns the newest snapshot of stream after checking its state_hash; no snapshot returns Seq 0, so replay starts at the first entry.
func (l *Log) Latest(ctx context.Context, stream string) (Snapshot, error) {
	var snap Snapshot
	err := l.pool.QueryRow(ctx, "SELECT seq, state, state_hash FROM seqlog_snapshots WHERE stream = $1 ORDER BY seq DESC LIMIT 1", stream).
		Scan(&snap.Seq, &snap.State, &snap.StateHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("seqlog: load snapshot of %s: %w", stream, err)
	}
	if got := sha256.Sum256(snap.State); !bytes.Equal(got[:], snap.StateHash) {
		return Snapshot{}, fmt.Errorf("%w: %s@%d", ErrCorruptSnapshot, stream, snap.Seq)
	}
	return snap, nil
}

func columns(entries []Entry) ([]int64, []string, [][]byte) {
	seqs := make([]int64, len(entries))
	ids := make([]string, len(entries))
	payloads := make([][]byte, len(entries))
	for i, e := range entries {
		seqs[i], ids[i], payloads[i] = e.Seq, e.MsgID, e.Payload
	}
	return seqs, ids, payloads
}

func contiguous(last int64, seqs []int64) error {
	for i, seq := range seqs {
		if want := last + int64(i) + 1; seq != want {
			return fmt.Errorf("%w: got seq %d, want %d", ErrGap, seq, want)
		}
	}
	return nil
}
