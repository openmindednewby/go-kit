package seqlog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/openmindednewby/go-kit/lease"
	"github.com/openmindednewby/go-kit/pg"
)

// AppendTx is Append inside the caller's transaction tx; nothing is stored unless the caller commits.
func (l *Log) AppendTx(ctx context.Context, tx pg.Tx, fence lease.Lease, stream string, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	return appendErr(stream, appendIn(ctx, tx, fence, stream, entries))
}

func appendIn(ctx context.Context, tx pg.Tx, fence lease.Lease, stream string, entries []Entry) error {
	if err := lease.Check(ctx, tx, fence); err != nil {
		return err
	}
	var last int64
	if err := tx.QueryRow(ctx, "SELECT COALESCE(max(seq), 0) FROM seqlog_entries WHERE stream = $1", stream).Scan(&last); err != nil {
		return fmt.Errorf("seqlog: read last seq of %s: %w", stream, err)
	}
	seqs, ids, payloads := columns(entries)
	if err := contiguous(last, seqs); err != nil {
		return fmt.Errorf("%w: stream %s ends at %d", err, stream, last)
	}
	_, err := tx.Exec(ctx, "INSERT INTO seqlog_entries (stream, seq, epoch, msg_id, payload) "+
		"SELECT $1, u.seq, $2, u.msg_id, u.payload FROM unnest($3::bigint[], $4::text[], $5::bytea[]) AS u(seq, msg_id, payload)",
		stream, fence.Epoch, seqs, ids, payloads)
	return err
}

func appendErr(stream string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolate && pgErr.ConstraintName == msgIDUnique {
		return fmt.Errorf("%w: stream %s: %s", ErrDuplicate, stream, pgErr.Detail)
	}
	if err != nil && !errors.Is(err, lease.ErrFenced) && !errors.Is(err, ErrGap) && !errors.Is(err, ErrDuplicate) {
		return fmt.Errorf("seqlog: append to %s: %w", stream, err)
	}
	return err
}
