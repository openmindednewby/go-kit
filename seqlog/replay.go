package seqlog

import (
	"context"
	"fmt"
	"iter"
)

// Replay yields the entries of stream after afterSeq in seq order, page by page; a missing seq yields ErrGap and stops.
func (l *Log) Replay(ctx context.Context, stream string, afterSeq int64) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		next := afterSeq + 1
		for {
			page, err := l.page(ctx, stream, next-1)
			if err != nil {
				yield(Entry{}, err)
				return
			}
			for _, e := range page {
				if e.Seq != next {
					yield(Entry{}, fmt.Errorf("%w: stream %s jumps from %d to %d", ErrGap, stream, next-1, e.Seq))
					return
				}
				if !yield(e, nil) {
					return
				}
				next++
			}
			if len(page) < pageSize {
				return
			}
		}
	}
}

func (l *Log) page(ctx context.Context, stream string, after int64) ([]Entry, error) {
	rows, err := l.pool.Query(ctx, "SELECT seq, msg_id, payload, epoch FROM seqlog_entries WHERE stream = $1 AND seq > $2 ORDER BY seq LIMIT $3",
		stream, after, pageSize)
	if err != nil {
		return nil, fmt.Errorf("seqlog: read %s after %d: %w", stream, after, err)
	}
	defer rows.Close()
	out := make([]Entry, 0, pageSize)
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Seq, &e.MsgID, &e.Payload, &e.Epoch); err != nil {
			return nil, fmt.Errorf("seqlog: scan %s: %w", stream, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("seqlog: read %s after %d: %w", stream, after, err)
	}
	return out, nil
}
