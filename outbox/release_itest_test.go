package outbox_test

import (
	"errors"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/outbox"
	"github.com/openmindednewby/go-kit/pg"
)

func TestFinish_WithTakenMessage_RemovesIt(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")

	err := outbox.Finish(t.Context(), db.Pool(), takeOne(t, db))

	if err != nil || rowCount(t, db) != 0 {
		t.Fatalf("err %v, rows %d; want nil and 0", err, rowCount(t, db))
	}
}

func TestFinish_WhenCallerRollsBack_KeepsTheMessage(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")
	m := takeOne(t, db)

	err := db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		if err := outbox.Finish(t.Context(), tx, m); err != nil {
			return err
		}
		return errCallerFail
	})

	if !errors.Is(err, errCallerFail) || rowCount(t, db) != 1 {
		t.Fatalf("err %v, rows %d; want the caller's error and the row still there", err, rowCount(t, db))
	}
}

func TestFinish_WhenAnotherTakerTookOver_ReturnsErrLostAndKeepsTheMessage(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")
	stale := takeOne(t, db)
	expireHold(t, db)
	current := takeOne(t, db)

	finishErr := outbox.Finish(t.Context(), db.Pool(), stale)
	putBackErr := outbox.PutBack(t.Context(), db.Pool(), stale, time.Now())

	if !errors.Is(finishErr, outbox.ErrLost) || !errors.Is(putBackErr, outbox.ErrLost) {
		t.Fatalf("stale finish %v, stale put back %v; want ErrLost twice", finishErr, putBackErr)
	}
	if err := outbox.Finish(t.Context(), db.Pool(), current); err != nil {
		t.Fatalf("current finish: %v; want nil", err)
	}
}

func TestPutBack_WithATime_ReturnsTheMessageOnlyFromThen(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")
	if err := outbox.PutBack(t.Context(), db.Pool(), takeOne(t, db), time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("put back in an hour: %v", err)
	}
	early := take(t, db.Pool(), 10)
	expireHold(t, db)
	if err := outbox.PutBack(t.Context(), db.Pool(), takeOne(t, db), time.Now().Add(-time.Second)); err != nil {
		t.Fatalf("put back due: %v", err)
	}

	got := takeOne(t, db)

	if len(early) != 0 || got.Attempt != 3 || string(got.Payload) != `{"ref": "a"}` {
		t.Fatalf("early %d, message %+v; want nothing early and attempt 3 with the same payload", len(early), got)
	}
}

func TestFinish_WhenAlreadyPutBack_ReturnsErrLostAndKeepsTheMessage(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")
	m := takeOne(t, db)
	if err := outbox.PutBack(t.Context(), db.Pool(), m, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("put back: %v", err)
	}

	err := outbox.Finish(t.Context(), db.Pool(), m)

	if !errors.Is(err, outbox.ErrLost) || rowCount(t, db) != 1 {
		t.Fatalf("err %v, rows %d; want ErrLost and the row still there", err, rowCount(t, db))
	}
}
