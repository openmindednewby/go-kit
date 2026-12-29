package demolimit_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/auth/authtest"
	"github.com/openmindednewby/go-kit/demolimit"
	"github.com/openmindednewby/go-kit/httpx/problem"
)

const (
	issuer      = "https://kc.test/realms/shop"
	audience    = "shop-api"
	demoRole    = "shop-demo"
	demoTenant  = "tenant-demo"
	otherTenant = "tenant-other"
	reached     = http.StatusTeapot
)

type call struct {
	roles  []string
	tenant string
	method string
	path   string
}

func config() demolimit.Config {
	return demolimit.Config{Role: demoRole, Tenants: []string{demoTenant}, Routes: []string{"GET /v1/items", "DELETE /v1/items/{id}"}}
}

func newLimit(t *testing.T, cfg demolimit.Config) *demolimit.Limit {
	t.Helper()
	limit, err := demolimit.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return limit
}

func handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(reached) })
}

func send(t *testing.T, cfg demolimit.Config, c call) *httptest.ResponseRecorder {
	t.Helper()
	signer := authtest.NewSigner(issuer)
	verifier, err := auth.NewVerifier(auth.Config{Issuer: issuer, Audience: audience, Keys: signer.Keys()})
	if err != nil {
		t.Fatalf("NewVerifier: %v", err)
	}
	raw, err := signer.Sign(authtest.Token{Audience: audience, Subject: "user-1", TenantID: c.tenant, Roles: c.roles})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(c.method, c.path, nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	auth.Middleware(verifier)(newLimit(t, cfg).Middleware(handler())).ServeHTTP(rec, req)
	return rec
}

func TestMiddleware_WithDemoRoleOnAListedRouteInADemoTenant_ReachesTheHandler(t *testing.T) {
	t.Parallel()
	calls := map[string]call{
		"read":          {[]string{demoRole}, demoTenant, http.MethodGet, "/v1/items"},
		"change":        {[]string{demoRole}, demoTenant, http.MethodDelete, "/v1/items/7"},
		"second role":   {[]string{"shopper", demoRole}, demoTenant, http.MethodGet, "/v1/items"},
		"query ignored": {[]string{demoRole}, demoTenant, http.MethodGet, "/v1/items?page=2"},
	}
	for name, c := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := send(t, config(), c)

			if rec.Code != reached {
				t.Fatalf("status %d, want the handler's %d", rec.Code, reached)
			}
		})
	}
}

func TestMiddleware_WithDemoRoleOutsideItsTenantsOrRoutes_Returns403(t *testing.T) {
	t.Parallel()
	calls := map[string]call{
		"other tenant":             {[]string{demoRole}, otherTenant, http.MethodGet, "/v1/items"},
		"tenant in another case":   {[]string{demoRole}, "Tenant-Demo", http.MethodGet, "/v1/items"},
		"unlisted route":           {[]string{demoRole}, demoTenant, http.MethodGet, "/v1/passwords"},
		"unlisted method":          {[]string{demoRole}, demoTenant, http.MethodPost, "/v1/items"},
		"below a listed route":     {[]string{demoRole}, demoTenant, http.MethodGet, "/v1/items/7"},
		"path that is not clean":   {[]string{demoRole}, demoTenant, http.MethodGet, "/v1/passwords/../items"},
		"demo role among others":   {[]string{"shopper", demoRole}, otherTenant, http.MethodGet, "/v1/items"},
		"slash escaped in the id":  {[]string{demoRole}, demoTenant, http.MethodGet, "/v1%2Fitems"},
		"trailing slash not named": {[]string{demoRole}, demoTenant, http.MethodGet, "/v1/items/"},
	}
	for name, c := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := send(t, config(), c)

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status %d, want 403", rec.Code)
			}
		})
	}
}

func TestMiddleware_WhenTheTenantOrRouteListIsEmpty_RefusesTheDemoRole(t *testing.T) {
	t.Parallel()
	routes := []string{"GET /v1/items"}
	configs := map[string]demolimit.Config{
		"no tenants":     {Role: demoRole, Routes: routes},
		"empty tenants":  {Role: demoRole, Tenants: []string{}, Routes: routes},
		"a blank tenant": {Role: demoRole, Tenants: []string{""}, Routes: routes},
		"no routes":      {Role: demoRole, Tenants: []string{demoTenant}},
	}
	for name, cfg := range configs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := send(t, cfg, call{roles: []string{demoRole}, tenant: demoTenant, method: http.MethodGet, path: "/v1/items"})

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status %d, want 403", rec.Code)
			}
		})
	}
}

func TestMiddleware_WithoutTheDemoRole_ReachesTheHandlerInEveryTenant(t *testing.T) {
	t.Parallel()
	calls := map[string]call{
		"demo tenant":            {[]string{"shopper"}, demoTenant, http.MethodPost, "/v1/passwords"},
		"other tenant":           {[]string{"shopper"}, otherTenant, http.MethodPost, "/v1/passwords"},
		"no roles":               {nil, otherTenant, http.MethodPost, "/v1/passwords"},
		"role with a like name":  {[]string{demoRole + "-admin"}, otherTenant, http.MethodPost, "/v1/passwords"},
		"role in another casing": {[]string{"Shop-Demo"}, otherTenant, http.MethodPost, "/v1/passwords"},
	}
	for name, c := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := send(t, config(), c)

			if rec.Code != reached {
				t.Fatalf("status %d, want the handler's %d", rec.Code, reached)
			}
		})
	}
}

func TestMiddleware_WithoutClaimsOnTheRequest_Returns403(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()

	newLimit(t, config()).Middleware(handler()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/items", nil))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
}

func TestMiddleware_WhenItRefuses_WritesTheDemoAccountProblem(t *testing.T) {
	t.Parallel()

	rec := send(t, config(), call{roles: []string{demoRole}, tenant: otherTenant, method: http.MethodGet, path: "/v1/items"})

	var got problem.Details
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if rec.Header().Get("Content-Type") != problem.ContentType || got.Type != "/problems/demo_account" || got.Status != http.StatusForbidden {
		t.Fatalf("content-type %q body %+v, want a 403 problem typed /problems/demo_account", rec.Header().Get("Content-Type"), got)
	}
}

func TestNew_WithBadConfig_ReturnsErrConfig(t *testing.T) {
	t.Parallel()
	configs := map[string]demolimit.Config{
		"no role":              {Tenants: []string{demoTenant}},
		"blank role":           {Role: "  "},
		"open wildcard":        {Role: demoRole, Routes: []string{"GET /v1/items/{id"}},
		"no path":              {Role: demoRole, Routes: []string{"GET "}},
		"no method":            {Role: demoRole, Routes: []string{"/v1/items"}},
		"empty pattern":        {Role: demoRole, Routes: []string{""}},
		"same route twice":     {Role: demoRole, Routes: []string{"GET /v1/items", "GET /v1/items"}},
		"bad after a good one": {Role: demoRole, Routes: []string{"GET /v1/items", "GET v1"}},
	}
	for name, cfg := range configs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			limit, err := demolimit.New(cfg)

			if !errors.Is(err, demolimit.ErrConfig) || limit != nil {
				t.Fatalf("limit %v err %v, want ErrConfig and no limit", limit, err)
			}
		})
	}
}

func TestNew_WhenTheCallerChangesItsTenantsLater_KeepsTheFirstOnes(t *testing.T) {
	t.Parallel()
	cfg := config()
	limit := newLimit(t, cfg)
	cfg.Tenants[0] = otherTenant
	signer := authtest.NewSigner(issuer)
	verifier, err := auth.NewVerifier(auth.Config{Issuer: issuer, Audience: audience, Keys: signer.Keys()})
	if err != nil {
		t.Fatalf("NewVerifier: %v", err)
	}
	raw, err := signer.Sign(authtest.Token{Audience: audience, Subject: "user-1", TenantID: otherTenant, Roles: []string{demoRole}})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()

	auth.Middleware(verifier)(limit.Middleware(handler())).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
}
