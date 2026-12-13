package idempotency_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/idempotency"
	"github.com/openmindednewby/go-kit/pgtest"
)

func abandonClaim(t *testing.T, db *pgtest.DB, key string) {
	t.Helper()
	if _, err := db.Pool().Exec(context.Background(), "UPDATE platform.idempotency_keys SET claimed_at = now() - interval '2 hours' WHERE idem_key = $1", key); err != nil {
		t.Fatalf("abandon claim: %v", err)
	}
}

func TestMiddleware_WhenStaleOwnerCompletesAfterPruneAndNewClaim_KeepsNewOwnersResponse(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	store := idempotency.NewStore(db.Pool())
	stale, fresh := newGatedCall(http.StatusCreated, `{"by":"A"}`), newGatedCall(http.StatusCreated, `{"by":"B"}`)
	effect, _ := gatedHandler(stale, fresh)
	h := idempotency.Middleware(store, aliceOptions(30*time.Second))(effect)
	staleDone := serveAsync(h, "key-1")
	<-stale.started
	abandonClaim(t, db, "key-1")
	if _, err := store.Prune(context.Background(), time.Hour); err != nil {
		t.Fatalf("prune: %v", err)
	}
	freshDone := serveAsync(h, "key-1")
	<-fresh.started
	close(stale.proceed)
	<-staleDone
	close(fresh.proceed)
	<-freshDone
	replay := httptest.NewRecorder()

	h.ServeHTTP(replay, topUp("key-1"))

	if replay.Code != http.StatusCreated || replay.Body.String() != `{"by":"B"}` {
		t.Fatalf("replay %d %q; want B's 201 {\"by\":\"B\"}: A's token from the pruned row must not match B's new claim", replay.Code, replay.Body.String())
	}
}

func TestPrune_WithRetentionUnderMinPruneAge_ReturnsErrRetentionTooShort(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	store := idempotency.NewStore(db.Pool())
	plantClaim(t, db, "key-abandoned", "2 hours")

	deleted, err := store.Prune(context.Background(), idempotency.MinPruneAge-time.Second)

	var left int
	_ = db.Pool().QueryRow(context.Background(), "SELECT count(*) FROM platform.idempotency_keys").Scan(&left)
	if !errors.Is(err, idempotency.ErrRetentionTooShort) || deleted != 0 || left != 1 {
		t.Fatalf("Prune = %d, %v, %d left; want ErrRetentionTooShort and the claim kept", deleted, err, left)
	}
}
