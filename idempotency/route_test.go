package idempotency_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/idempotency"
)

var ok = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })

func TestMiddleware_WithoutIdempotencyKey_Returns400Problem(t *testing.T) {
	h := idempotency.Middleware(nil, idempotency.Options{Route: "POST /v1/top-up"})(ok)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/top-up", strings.NewReader(`{"amount":"10"}`)))

	if rec.Code != http.StatusBadRequest || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("status %d content-type %q; want 400 application/problem+json", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestCheckRoutes_WithMoneyRouteWithoutMiddleware_ReturnsErrUnguardedMoneyRoute(t *testing.T) {
	routes := []idempotency.Route{{Pattern: "POST /v1/top-up", MoneyMoving: true, Handler: ok}}

	err := idempotency.CheckRoutes(routes)

	if !errors.Is(err, idempotency.ErrUnguardedMoneyRoute) || !strings.Contains(err.Error(), "POST /v1/top-up") {
		t.Fatalf("CheckRoutes = %v; want ErrUnguardedMoneyRoute naming POST /v1/top-up", err)
	}
}

func TestCheckRoutes_WithMoneyRouteWrapped_ReturnsNil(t *testing.T) {
	guarded := idempotency.Middleware(nil, idempotency.Options{Route: "POST /v1/top-up"})(ok)
	routes := []idempotency.Route{
		{Pattern: "POST /v1/top-up", MoneyMoving: true, Handler: guarded},
		{Pattern: "GET /v1/balances", Handler: ok},
		{Pattern: "POST /v1/withdraw", MoneyMoving: true, Handler: ok},
	}

	err := idempotency.CheckRoutes(routes[:2])
	unguarded := idempotency.CheckRoutes(routes)

	if err != nil || !errors.Is(unguarded, idempotency.ErrUnguardedMoneyRoute) {
		t.Fatalf("guarded routes = %v, with unguarded withdraw = %v; want nil then ErrUnguardedMoneyRoute", err, unguarded)
	}
}
