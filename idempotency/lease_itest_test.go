package idempotency_test

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/idempotency"
	"github.com/openmindednewby/go-kit/pgtest"
)

const (
	topUpRoute = "POST /v1/top-up"
	topUpBody  = `{"amount":"10"}`
)

func topUp(key string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/v1/top-up", strings.NewReader(topUpBody))
	req.Header.Set(idempotency.HeaderKey, key)
	return req
}

func aliceOptions(lease time.Duration) idempotency.Options {
	return idempotency.Options{Route: topUpRoute, Lease: lease, Identity: func(*http.Request) (idempotency.Subject, bool) {
		return idempotency.Subject{TenantID: "t1", UserSub: "alice"}, true
	}}
}

func counting(effects *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		effects.Add(1)
		w.WriteHeader(http.StatusCreated)
	})
}

func plantClaim(t *testing.T, db *pgtest.DB, key, age string) {
	t.Helper()
	hash := sha256.Sum256([]byte(topUpBody))
	_, err := db.Pool().Exec(context.Background(), "INSERT INTO platform.idempotency_keys (tenant_id, user_sub, route, idem_key, request_hash, claimed_at) "+
		"VALUES ('t1', 'alice', $1, $2, $3, now() - $4::interval)", topUpRoute, key, hash[:], age)
	if err != nil {
		t.Fatalf("plant claim: %v", err)
	}
}

func TestMiddleware_WhenClientCancelsMidRequest_ReplaysStoredResponse(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	var effects atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	effect := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		effects.Add(1)
		cancel()
		w.WriteHeader(http.StatusCreated)
	})
	h := idempotency.Middleware(idempotency.NewStore(db.Pool()), aliceOptions(30*time.Second))(effect)
	h.ServeHTTP(httptest.NewRecorder(), topUp("key-1").WithContext(ctx))
	retry := httptest.NewRecorder()

	h.ServeHTTP(retry, topUp("key-1"))

	if retry.Code != http.StatusCreated || effects.Load() != 1 {
		t.Fatalf("retry status %d, effects %d; want the stored 201 replayed and 1 effect", retry.Code, effects.Load())
	}
}

func TestMiddleware_WithExpiredLease_ReclaimsKey(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	plantClaim(t, db, "key-1", "1 minute")
	var effects atomic.Int32
	h := idempotency.Middleware(idempotency.NewStore(db.Pool()), aliceOptions(30*time.Second))(counting(&effects))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, topUp("key-1"))

	if rec.Code != http.StatusCreated || effects.Load() != 1 {
		t.Fatalf("status %d, effects %d; want 201 and 1 effect after a 30 s lease expired 1 minute ago", rec.Code, effects.Load())
	}
}

func TestMiddleware_WithLiveLease_Returns409(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	plantClaim(t, db, "key-1", "1 second")
	var effects atomic.Int32
	h := idempotency.Middleware(idempotency.NewStore(db.Pool()), aliceOptions(30*time.Second))(counting(&effects))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, topUp("key-1"))

	if rec.Code != http.StatusConflict || effects.Load() != 0 {
		t.Fatalf("status %d, effects %d; want 409 and no effect inside a 30 s lease claimed 1 second ago", rec.Code, effects.Load())
	}
}

func TestPrune_WithCompletedKeyOlderThanCutoff_DeletesOnlyIt(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	store := idempotency.NewStore(db.Pool())
	var effects atomic.Int32
	h := idempotency.Middleware(store, aliceOptions(30*time.Second))(counting(&effects))
	h.ServeHTTP(httptest.NewRecorder(), topUp("key-old"))
	h.ServeHTTP(httptest.NewRecorder(), topUp("key-new"))
	plantClaim(t, db, "key-running", "10 minutes")
	if _, err := db.Pool().Exec(context.Background(), "UPDATE platform.idempotency_keys SET completed_at = now() - interval '2 hours' WHERE idem_key = 'key-old'"); err != nil {
		t.Fatalf("age key-old: %v", err)
	}

	deleted, err := store.Prune(context.Background(), time.Hour)

	var left []string
	rows, _ := db.Pool().Query(context.Background(), "SELECT idem_key FROM platform.idempotency_keys ORDER BY idem_key")
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		left = append(left, k)
	}
	rows.Close()
	if err != nil || deleted != 1 || strings.Join(left, ",") != "key-new,key-running" {
		t.Fatalf("Prune = %d, %v, left %v; want 1 deleted and key-new,key-running kept", deleted, err, left)
	}
}

func TestPrune_WithClaimNeverCompletedOlderThanCutoff_DeletesIt(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	store := idempotency.NewStore(db.Pool())
	plantClaim(t, db, "key-abandoned", "2 hours")
	plantClaim(t, db, "key-recent", "10 minutes")

	deleted, err := store.Prune(context.Background(), time.Hour)

	var left string
	_ = db.Pool().QueryRow(context.Background(), "SELECT string_agg(idem_key, ',' ORDER BY idem_key) FROM platform.idempotency_keys").Scan(&left)
	if err != nil || deleted != 1 || left != "key-recent" {
		t.Fatalf("Prune = %d, %v, left %q; want the claim abandoned 2 hours ago deleted and key-recent kept", deleted, err, left)
	}
}
