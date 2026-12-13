package idempotency_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/idempotency"
	"github.com/openmindednewby/go-kit/pgtest"
)

type gatedCall struct {
	started chan struct{}
	proceed chan struct{}
	status  int
	body    string
}

func newGatedCall(status int, body string) *gatedCall {
	return &gatedCall{started: make(chan struct{}), proceed: make(chan struct{}), status: status, body: body}
}

func gatedHandler(calls ...*gatedCall) (http.Handler, *atomic.Int32) {
	var effects atomic.Int32
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(effects.Add(1)) - 1
		if n >= len(calls) {
			w.WriteHeader(http.StatusCreated)
			return
		}
		c := calls[n]
		close(c.started)
		<-c.proceed
		w.WriteHeader(c.status)
		_, _ = w.Write([]byte(c.body))
	}), &effects
}

func serveAsync(h http.Handler, key string) chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), topUp(key))
	}()
	return done
}

func expireClaim(t *testing.T, db *pgtest.DB, key string) {
	t.Helper()
	if _, err := db.Pool().Exec(context.Background(), "UPDATE platform.idempotency_keys SET claimed_at = now() - interval '1 minute' WHERE idem_key = $1", key); err != nil {
		t.Fatalf("expire claim: %v", err)
	}
}

func TestMiddleware_WhenStaleOwnerCompletesAfterReclaim_KeepsNewOwnersResponse(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	slow, fast := newGatedCall(http.StatusCreated, `{"by":"A"}`), newGatedCall(http.StatusCreated, `{"by":"B"}`)
	effect, _ := gatedHandler(slow, fast)
	h := idempotency.Middleware(idempotency.NewStore(db.Pool()), aliceOptions(30*time.Second))(effect)
	slowDone := serveAsync(h, "key-1")
	<-slow.started
	expireClaim(t, db, "key-1")
	close(fast.proceed)
	h.ServeHTTP(httptest.NewRecorder(), topUp("key-1"))
	close(slow.proceed)
	<-slowDone
	replay := httptest.NewRecorder()

	h.ServeHTTP(replay, topUp("key-1"))

	if replay.Code != http.StatusCreated || replay.Body.String() != `{"by":"B"}` {
		t.Fatalf("replay %d %q; want B's stored 201 {\"by\":\"B\"} kept after A's late complete", replay.Code, replay.Body.String())
	}
}

func TestMiddleware_WhenStaleOwnerReleasesAfterReclaim_KeepsNewOwnersClaim(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	slow, fast := newGatedCall(http.StatusInternalServerError, ""), newGatedCall(http.StatusCreated, "")
	effect, effects := gatedHandler(slow, fast)
	h := idempotency.Middleware(idempotency.NewStore(db.Pool()), aliceOptions(30*time.Second))(effect)
	slowDone := serveAsync(h, "key-1")
	<-slow.started
	expireClaim(t, db, "key-1")
	fastDone := serveAsync(h, "key-1")
	<-fast.started
	close(slow.proceed)
	<-slowDone
	third := httptest.NewRecorder()

	h.ServeHTTP(third, topUp("key-1"))

	close(fast.proceed)
	<-fastDone
	if third.Code != http.StatusConflict || effects.Load() != 2 {
		t.Fatalf("third request %d, effects %d; want 409 while B still holds its claim after A's late release, 2 effects", third.Code, effects.Load())
	}
}
