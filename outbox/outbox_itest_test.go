package outbox_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/outbox"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
	"github.com/openmindednewby/go-kit/tenant"
)

const (
	topic = "send"
	hold  = 3 * time.Minute
)

var (
	scope         = tenant.NewScope("t1")
	errCallerFail = errors.New("caller failed")
)

type work struct {
	Ref string `json:"ref"`
}

func newDB(t *testing.T) *pgtest.DB {
	t.Helper()
	return pgtest.New(t, outbox.Migrations())
}

func add(t *testing.T, db *pgtest.DB, refs ...string) {
	t.Helper()
	for _, ref := range refs {
		if err := outbox.Add(t.Context(), db.Pool(), scope, outbox.Draft{Topic: topic, Payload: work{Ref: ref}}); err != nil {
			t.Fatalf("add %s: %v", ref, err)
		}
	}
}

func take(t *testing.T, db pg.Tx, limit int) []outbox.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := outbox.Take(ctx, db, outbox.TakeOptions{Topic: topic, Limit: limit, Hold: hold})
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	return got
}

func takeOne(t *testing.T, db *pgtest.DB) outbox.Message {
	t.Helper()
	got := take(t, db.Pool(), 10)
	if len(got) != 1 {
		t.Fatalf("took %d messages; want 1", len(got))
	}
	return got[0]
}

func expireHold(t *testing.T, db *pgtest.DB) {
	t.Helper()
	db.Exec(t, "UPDATE platform.outbox_messages SET due_at = now() - interval '1 second'")
}

func rowCount(t *testing.T, db *pgtest.DB) int {
	t.Helper()
	return db.Count(t, "SELECT count(*) FROM platform.outbox_messages")
}

func payloads(messages []outbox.Message) string {
	out := ""
	for _, m := range messages {
		out += string(m.Payload)
	}
	return out
}

func TestAdd_WhenCallerRollsBack_StoresNothing(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	err := db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		if err := outbox.Add(t.Context(), tx, scope, outbox.Draft{Topic: topic, Payload: work{Ref: "a"}}); err != nil {
			return err
		}
		return errCallerFail
	})

	if !errors.Is(err, errCallerFail) || rowCount(t, db) != 0 {
		t.Fatalf("err %v, rows %d; want the caller's error and 0 rows", err, rowCount(t, db))
	}
}

func TestAdd_WhenCallerCommits_IsTakenWithTenantAndPayload(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	err := db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		return outbox.Add(t.Context(), tx, scope, outbox.Draft{Topic: topic, Payload: work{Ref: "a"}})
	})

	got := takeOne(t, db)
	if err != nil || got.Tenant.ID() != "t1" || got.Topic != topic || string(got.Payload) != `{"ref": "a"}` || got.Attempt != 1 {
		t.Fatalf("err %v, message %+v payload %s; want tenant t1, topic send, ref a, attempt 1", err, got, got.Payload)
	}
}

func TestAdd_WithoutTenant_ReturnsErrMissing(t *testing.T) {
	t.Parallel()
	db := newDB(t)

	err := outbox.Add(t.Context(), db.Pool(), tenant.Scope{}, outbox.Draft{Topic: topic, Payload: work{Ref: "a"}})

	if !errors.Is(err, tenant.ErrMissing) || rowCount(t, db) != 0 {
		t.Fatalf("err %v, rows %d; want tenant.ErrMissing and 0 rows", err, rowCount(t, db))
	}
}

func TestTake_WithFutureOrOtherTopicRows_ReturnsOnlyDueRowsOldestFirst(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	now := time.Now()
	for _, d := range []outbox.Draft{
		{Topic: topic, Payload: work{Ref: "newer"}, Due: now.Add(-time.Minute)},
		{Topic: topic, Payload: work{Ref: "older"}, Due: now.Add(-time.Hour)},
		{Topic: topic, Payload: work{Ref: "future"}, Due: now.Add(time.Hour)},
		{Topic: "other", Payload: work{Ref: "other"}, Due: now.Add(-time.Hour)},
	} {
		if err := outbox.Add(t.Context(), db.Pool(), scope, d); err != nil {
			t.Fatalf("add: %v", err)
		}
	}

	got := payloads(take(t, db.Pool(), 10))

	if got != `{"ref": "older"}{"ref": "newer"}` {
		t.Fatalf("took %s; want older then newer", got)
	}
}

func TestTake_WhenAnotherTakerHoldsRowsInAnOpenTransaction_ReturnsTheRestWithoutWaiting(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a", "b", "c")
	var first, second []outbox.Message

	err := db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		first = take(t, tx, 2)
		second = take(t, db.Pool(), 10)
		return nil
	})

	if err != nil || payloads(first) != `{"ref": "a"}{"ref": "b"}` || payloads(second) != `{"ref": "c"}` {
		t.Fatalf("err %v, first %s, second %s; want a and b, then c", err, payloads(first), payloads(second))
	}
}

func TestTake_WithTwoTakersAtOnce_GivesEachMessageToOneTaker(t *testing.T) {
	t.Parallel()
	const messages, takers, batch = 60, 2, 3
	db := newDB(t)
	for i := range messages {
		add(t, db, fmt.Sprint(i))
	}
	taken := make([][]outbox.Message, takers)
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i := range takers {
		wg.Go(func() {
			<-start
			for {
				got, err := outbox.Take(t.Context(), db.Pool(), outbox.TakeOptions{Topic: topic, Limit: batch, Hold: hold})
				if err != nil {
					t.Errorf("take: %v", err)
				}
				if len(got) == 0 {
					return
				}
				taken[i] = append(taken[i], got...)
			}
		})
	}
	close(start)
	wg.Wait()

	seen := map[int64]int{}
	for _, m := range append(taken[0], taken[1]...) {
		seen[m.ID]++
	}
	if len(seen) != messages || len(taken[0])+len(taken[1]) != messages {
		t.Fatalf("%d distinct of %d taken; want %d of %d", len(seen), len(taken[0])+len(taken[1]), messages, messages)
	}
}

func TestTake_WhenTakerCrashedBeforeFinish_ReturnsTheMessageOnlyAfterTheHold(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")
	crashed := takeOne(t, db)
	during := take(t, db.Pool(), 10)
	expireHold(t, db)

	again := takeOne(t, db)

	if len(during) != 0 || again.ID != crashed.ID || again.Attempt != 2 {
		t.Fatalf("during the hold %d, after it %+v; want 0, then the same message as attempt 2", len(during), again)
	}
}

func TestTake_WithoutLimitOrHold_ReturnsAnErrorAndTakesNothing(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	add(t, db, "a")

	for _, o := range []outbox.TakeOptions{{Topic: topic, Limit: 0, Hold: hold}, {Topic: topic, Limit: 1}} {
		if _, err := outbox.Take(t.Context(), db.Pool(), o); err == nil {
			t.Errorf("take with %+v succeeded; want an error", o)
		}
	}

	if got := takeOne(t, db); got.Attempt != 1 {
		t.Fatalf("attempt %d; want 1, the refused calls took nothing", got.Attempt)
	}
}

func TestTake_WithManyRows_ReadsThroughTheIndex(t *testing.T) {
	t.Parallel()
	db := newDB(t)
	db.Exec(t, "INSERT INTO platform.outbox_messages (tenant_id, topic, payload, due_at) SELECT 't1', 'topic-' || g % 50, '{}', now() - g * interval '1 second' FROM generate_series(1, 5000) g")
	db.Exec(t, "ANALYZE platform.outbox_messages")

	db.AssertPlan(t, func() {
		if _, err := outbox.Take(t.Context(), db.Pool(), outbox.TakeOptions{Topic: "topic-7", Limit: 5, Hold: hold}); err != nil {
			t.Fatalf("take: %v", err)
		}
	})
}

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
