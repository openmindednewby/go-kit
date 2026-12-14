package seqlog_test

import (
	"context"
	"errors"
	"testing"

	"github.com/openmindednewby/go-kit/lease"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/seqlog"
)

var errCallerAbort = errors.New("caller aborted after the append")

func (f fixture) appendInCallerTx(fence lease.Lease, batch []seqlog.Entry, commit bool) error {
	ctx := context.Background()
	return f.db.Pool().InTx(ctx, func(tx pg.Tx) error {
		if err := f.log.AppendTx(ctx, tx, fence, stream, batch); err != nil {
			return err
		}
		if !commit {
			return errCallerAbort
		}
		return nil
	})
}

func TestAppendTx_WithCallerRollback_StoresNothing(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "owner-a")

	err := f.appendInCallerTx(fence, entries(1, 3), false)

	if !errors.Is(err, errCallerAbort) || f.db.Count(t, "SELECT count(*) FROM seqlog_entries") != 0 {
		t.Fatalf("AppendTx then abort = %v; want errCallerAbort and 0 entries", err)
	}
}

func TestAppendTx_WithCallerCommit_StoresEntries(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "owner-a")

	err := f.appendInCallerTx(fence, entries(1, 3), true)

	got, replayErr := f.replay(0)
	if err != nil || replayErr != nil || len(got) != 3 || got[2].Seq != 3 {
		t.Fatalf("AppendTx then commit = %v, replay %v with %d entries; want nil, nil, 3 entries ending at seq 3", err, replayErr, len(got))
	}
}

func TestAppendTx_WithGap_ReturnsErrGap(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "owner-a")

	err := f.appendInCallerTx(fence, entries(2, 3), true)

	if !errors.Is(err, seqlog.ErrGap) || f.db.Count(t, "SELECT count(*) FROM seqlog_entries") != 0 {
		t.Fatalf("AppendTx from seq 2 on an empty stream = %v; want ErrGap and 0 entries", err)
	}
}

func TestAppendTx_WithReusedMsgID_ReturnsErrDuplicate(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "owner-a")
	f.append(t, fence, []seqlog.Entry{{Seq: 1, MsgID: "m-1", Payload: []byte("a")}})

	err := f.appendInCallerTx(fence, []seqlog.Entry{{Seq: 2, MsgID: "m-1", Payload: []byte("b")}}, true)

	if !errors.Is(err, seqlog.ErrDuplicate) {
		t.Fatalf("AppendTx with msg id m-1 again = %v; want ErrDuplicate", err)
	}
}
