package idempotency_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/idempotency"
	"github.com/openmindednewby/go-kit/pgtest"
)

const parallel = 20

func TestSameKey_20Parallel_OneEffect(t *testing.T) {
	db := pgtest.New(t, idempotency.Migrations())
	var effects atomic.Int32
	effect := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		effects.Add(1)
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"journal":"j1"}`))
	})
	identity := func(*http.Request) (idempotency.Subject, bool) {
		return idempotency.Subject{TenantID: "t1", UserSub: "alice"}, true
	}
	h := idempotency.Middleware(idempotency.NewStore(db.Pool()), idempotency.Options{Route: "POST /v1/top-up", Identity: identity})(effect)
	codes := make([]int, parallel)
	var wg sync.WaitGroup
	for i := range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/v1/top-up", strings.NewReader(`{"amount":"10"}`))
			req.Header.Set(idempotency.HeaderKey, "key-1")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			codes[i] = rec.Code
		}()
	}

	wg.Wait()

	created := 0
	for _, c := range codes {
		if c != http.StatusCreated && c != http.StatusConflict {
			t.Fatalf("status %d; want 201 (first or stored replay) or 409 in-progress", c)
		}
		if c == http.StatusCreated {
			created++
		}
	}
	if effects.Load() != 1 || created == 0 {
		t.Fatalf("effects %d, 201 responses %d; want exactly 1 effect and at least one 201", effects.Load(), created)
	}
}
