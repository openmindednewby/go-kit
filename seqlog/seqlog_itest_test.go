package seqlog_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/openmindednewby/go-kit/lease"
	"github.com/openmindednewby/go-kit/pgtest"
	"github.com/openmindednewby/go-kit/seqlog"
)

const (
	stream = "stream-a"
	ttl    = 30 * time.Second
)

type fixture struct {
	db     *pgtest.DB
	leases *lease.Store
	log    *seqlog.Log
}

func readMigration(t *testing.T, fsys fs.FS, name string) []byte {
	t.Helper()
	body, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatalf("read migration %s: %v", name, err)
	}
	return body
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := pgtest.New(t, fstest.MapFS{
		"00001_lease.sql":  {Data: readMigration(t, lease.Migrations(), "00001_lease.sql")},
		"00002_seqlog.sql": {Data: readMigration(t, seqlog.Migrations(), "00001_seqlog.sql")},
	})
	return fixture{db: db, leases: lease.NewStore(db.Pool()), log: seqlog.New(db.Pool())}
}

func (f fixture) acquire(t *testing.T, holder string) lease.Lease {
	t.Helper()
	l, err := f.leases.Acquire(context.Background(), stream, holder, ttl)
	if err != nil {
		t.Fatalf("acquire as %s: %v", holder, err)
	}
	return l
}

func entries(from, to int64) []seqlog.Entry {
	out := make([]seqlog.Entry, 0, to-from+1)
	for seq := from; seq <= to; seq++ {
		out = append(out, seqlog.Entry{Seq: seq, MsgID: fmt.Sprintf("msg-%d", seq), Payload: []byte(fmt.Sprintf("p%d", seq))})
	}
	return out
}

func (f fixture) append(t *testing.T, fence lease.Lease, batch []seqlog.Entry) {
	t.Helper()
	if err := f.log.Append(context.Background(), fence, stream, batch); err != nil {
		t.Fatalf("append %d..: %v", batch[0].Seq, err)
	}
}

func (f fixture) replay(after int64) ([]seqlog.Entry, error) {
	var out []seqlog.Entry
	for e, err := range f.log.Replay(context.Background(), stream, after) {
		if err != nil {
			return out, err
		}
		out = append(out, e)
	}
	return out, nil
}

func seqs(es []seqlog.Entry) string {
	var b bytes.Buffer
	for _, e := range es {
		fmt.Fprintf(&b, "%d:%s ", e.Seq, e.Payload)
	}
	return b.String()
}

func TestAppend_WithContiguousBatches_ReplaysInSeqOrder(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 3))
	f.append(t, fence, entries(4, 5))

	got, err := f.replay(0)

	if err != nil || seqs(got) != "1:p1 2:p2 3:p3 4:p4 5:p5 " || got[4].Epoch != fence.Epoch {
		t.Fatalf("replay = %q, err %v; want 1..5 in order under epoch %d", seqs(got), err, fence.Epoch)
	}
}

func TestAppend_WhenStaleHolderAppendsAfterTakeover_ReturnsErrFencedAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	stale := f.acquire(t, "pod-a")
	f.append(t, stale, entries(1, 2))
	if _, err := f.db.Pool().Exec(context.Background(), "UPDATE leases SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	current := f.acquire(t, "pod-b")

	err := f.log.Append(context.Background(), stale, stream, entries(3, 3))

	f.append(t, current, entries(3, 3))
	got, _ := f.replay(0)
	if !errors.Is(err, lease.ErrFenced) || seqs(got) != "1:p1 2:p2 3:p3 " || got[2].Epoch != current.Epoch {
		t.Fatalf("stale append err %v, log %q; want ErrFenced and seq 3 written once by epoch %d", err, seqs(got), current.Epoch)
	}
}

func TestAppend_WithSeqNotFollowingLast_ReturnsErrGap(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 2))

	err := f.log.Append(context.Background(), fence, stream, entries(4, 4))

	if !errors.Is(err, seqlog.ErrGap) {
		t.Fatalf("err = %v; want ErrGap appending seq 4 after 2", err)
	}
}

func TestAppend_WithAppendedMsgID_ReturnsErrDuplicate(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 1))

	err := f.log.Append(context.Background(), fence, stream, []seqlog.Entry{{Seq: 2, MsgID: "msg-1", Payload: []byte("again")}})

	if !errors.Is(err, seqlog.ErrDuplicate) {
		t.Fatalf("err = %v; want ErrDuplicate for msg-1 delivered twice", err)
	}
}

func TestReplay_FromLatestSnapshot_ReturnsOnlyTheTailInOrder(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 5))
	if err := f.log.SaveSnapshot(context.Background(), fence, stream, seqlog.Snapshot{Seq: 3, State: []byte("state-at-3")}); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	want := sha256.Sum256([]byte("state-at-3"))

	snap, err := f.log.Latest(context.Background(), stream)

	tail, replayErr := f.replay(snap.Seq)
	if err != nil || replayErr != nil || snap.Seq != 3 || string(snap.State) != "state-at-3" || !bytes.Equal(snap.StateHash, want[:]) || seqs(tail) != "4:p4 5:p5 " {
		t.Fatalf("snapshot %d %q hash %x, tail %q, errs %v %v; want seq 3, sha256 state_hash, tail 4..5", snap.Seq, snap.State, snap.StateHash, seqs(tail), err, replayErr)
	}
}

func TestLatest_WithoutSnapshot_ReturnsSeqZero(t *testing.T) {
	f := newFixture(t)

	snap, err := f.log.Latest(context.Background(), stream)

	if err != nil || snap.Seq != 0 || snap.State != nil {
		t.Fatalf("snapshot %+v, err %v; want seq 0 and no state", snap, err)
	}
}

func TestLatest_WhenStateDoesNotMatchHash_ReturnsErrCorruptSnapshot(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 1))
	if err := f.log.SaveSnapshot(context.Background(), fence, stream, seqlog.Snapshot{Seq: 1, State: []byte("good")}); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	if _, err := f.db.Pool().Exec(context.Background(), "UPDATE seqlog_snapshots SET state = 'bad'::bytea"); err != nil {
		t.Fatalf("corrupt snapshot: %v", err)
	}

	_, err := f.log.Latest(context.Background(), stream)

	if !errors.Is(err, seqlog.ErrCorruptSnapshot) {
		t.Fatalf("err = %v; want ErrCorruptSnapshot when state no longer matches state_hash", err)
	}
}

func TestSaveSnapshot_WhenStaleHolder_ReturnsErrFenced(t *testing.T) {
	f := newFixture(t)
	stale := f.acquire(t, "pod-a")
	f.append(t, stale, entries(1, 1))
	if err := f.leases.Release(context.Background(), stale); err != nil {
		t.Fatalf("release: %v", err)
	}
	f.acquire(t, "pod-b")

	err := f.log.SaveSnapshot(context.Background(), stale, stream, seqlog.Snapshot{Seq: 1, State: []byte("late")})

	if !errors.Is(err, lease.ErrFenced) {
		t.Fatalf("err = %v; want ErrFenced for a snapshot from the released epoch", err)
	}
}

func TestReplay_WithGapInStoredEntries_ReturnsErrGap(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 2))
	if _, err := f.db.Pool().Exec(context.Background(), "INSERT INTO seqlog_entries (stream, seq, epoch, msg_id, payload) VALUES ($1, 4, $2, 'msg-4', 'p4')", stream, fence.Epoch); err != nil {
		t.Fatalf("plant gap: %v", err)
	}

	got, err := f.replay(0)

	if !errors.Is(err, seqlog.ErrGap) || seqs(got) != "1:p1 2:p2 " {
		t.Fatalf("replay %q, err %v; want 1..2 then ErrGap at 4", seqs(got), err)
	}
}

func TestReplay_WithMoreEntriesThanOnePage_ReturnsEveryEntryWithoutGap(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 1200))

	got, err := f.replay(0)

	if err != nil || len(got) != 1200 || got[1199].Seq != 1200 {
		t.Fatalf("replayed %d entries, err %v; want 1200 ending at seq 1200", len(got), err)
	}
}

func TestEntries_WhenUpdatedOrDeleted_AreRefused(t *testing.T) {
	f := newFixture(t)
	fence := f.acquire(t, "pod-a")
	f.append(t, fence, entries(1, 1))

	_, updateErr := f.db.Pool().Exec(context.Background(), "UPDATE seqlog_entries SET payload = 'x'::bytea")

	_, deleteErr := f.db.Pool().Exec(context.Background(), "DELETE FROM seqlog_entries")
	if updateErr == nil || deleteErr == nil {
		t.Fatalf("update err %v, delete err %v; want both refused on the insert-only log", updateErr, deleteErr)
	}
}
