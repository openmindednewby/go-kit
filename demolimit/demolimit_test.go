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

func appRoutes() []string {
	return []string{"/", "GET /v1/items", "POST /v1/items", "GET /v1/items/{id}", "DELETE /v1/items/{id}", "DELETE /v1/items/archive", "GET /v1/passwords", "POST /v1/passwords"}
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

func mounted(limit *demolimit.Limit) http.Handler {
	mux := http.NewServeMux()
	for _, pattern := range appRoutes() {
		mux.Handle(pattern, limit.Middleware(handler()))
	}
	return mux
}

func signedIn(t *testing.T, app http.Handler, token authtest.Token, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	signer := authtest.NewSigner(issuer)
	verifier, err := auth.NewVerifier(auth.Config{Issuer: issuer, Audience: audience, Keys: signer.Keys()})
	if err != nil {
		t.Fatalf("NewVerifier: %v", err)
	}
	token.Audience, token.Subject = audience, "user-1"
	raw, err := signer.Sign(token)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	auth.Middleware(verifier)(app).ServeHTTP(rec, req)
	return rec
}

func send(t *testing.T, cfg demolimit.Config, c call) *httptest.ResponseRecorder {
	t.Helper()
	return signedIn(t, mounted(newLimit(t, cfg)), authtest.Token{TenantID: c.tenant, Roles: c.roles}, c.method, c.path)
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
		"own route in a wildcard":  {[]string{demoRole}, demoTenant, http.MethodDelete, "/v1/items/archive"},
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

func TestMiddleware_WithoutAnyRoleInTheToken_Returns403(t *testing.T) {
	t.Parallel()
	tokens := map[string]authtest.Token{
		"realm roles empty":     {TenantID: demoTenant},
		"top-level roles empty": {TenantID: demoTenant, TopLevelRoles: true},
	}
	for name, token := range tokens {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rec := signedIn(t, mounted(newLimit(t, config())), token, http.MethodGet, "/v1/items")

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status %d, want 403", rec.Code)
			}
		})
	}
}

func TestMiddleware_WithTheDemoRoleAtTheTopLevelOfTheToken_LimitsIt(t *testing.T) {
	t.Parallel()
	token := authtest.Token{TenantID: demoTenant, Roles: []string{demoRole}, TopLevelRoles: true}
	wants := map[string]int{"/v1/items": reached, "/v1/passwords": http.StatusForbidden}
	for path, want := range wants {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			rec := signedIn(t, mounted(newLimit(t, config())), token, http.MethodGet, path)

			if rec.Code != want {
				t.Fatalf("status %d, want %d", rec.Code, want)
			}
		})
	}
}

func TestMiddleware_WhenNoRouterRanBeforeIt_RefusesTheDemoRole(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.Handle("GET /v1/items", handler())
	ahead := newLimit(t, config()).Middleware(mux)

	rec := signedIn(t, ahead, authtest.Token{TenantID: demoTenant, Roles: []string{demoRole}}, http.MethodGet, "/v1/items")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
}

func TestMiddleware_WhenAnotherRouterRunsBehindIt_KnownLimitLetsItsUnlistedRoutePass(t *testing.T) {
	t.Parallel()
	limit := newLimit(t, demolimit.Config{Role: demoRole, Tenants: []string{demoTenant}, Routes: []string{"GET /v1/items/{id}"}})
	inner := http.NewServeMux()
	inner.Handle("GET /v1/items/export", handler())
	outer := http.NewServeMux()
	outer.Handle("GET /v1/items/{id}", limit.Middleware(inner))

	rec := signedIn(t, outer, authtest.Token{TenantID: demoTenant, Roles: []string{demoRole}}, http.MethodGet, "/v1/items/export")

	if rec.Code != reached {
		t.Fatalf("status %d, want %d: the limit now sees the router behind it, so correct the README and the Middleware comment", rec.Code, reached)
	}
}

func TestMiddleware_WhenAListedPatternIsReusedUnderAStrippedPrefix_KnownLimitLetsItPass(t *testing.T) {
	t.Parallel()
	limit := newLimit(t, demolimit.Config{Role: demoRole, Tenants: []string{demoTenant}, Routes: []string{"GET /v1/items"}})
	inner := http.NewServeMux()
	inner.Handle("GET /v1/items", limit.Middleware(handler()))
	outer := http.NewServeMux()
	outer.Handle("/admin/", http.StripPrefix("/admin", inner))

	rec := signedIn(t, outer, authtest.Token{TenantID: demoTenant, Roles: []string{demoRole}}, http.MethodGet, "/admin/v1/items")

	if rec.Code != reached {
		t.Fatalf("status %d, want %d: the limit now sees the stripped prefix, so correct the README and the Middleware comment", rec.Code, reached)
	}
}

func TestNew_WhenTheCallerChangesItsRoutesLater_KeepsTheFirstOnes(t *testing.T) {
	t.Parallel()
	cfg := config()
	limit := newLimit(t, cfg)
	cfg.Routes[0] = "GET /v1/passwords"

	rec := signedIn(t, mounted(limit), authtest.Token{TenantID: demoTenant, Roles: []string{demoRole}}, http.MethodGet, "/v1/passwords")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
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
		"space after the role": {Role: demoRole + " "},
		"space before a role":  {Role: " " + demoRole},
		"line end in the role": {Role: demoRole + "\n"},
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

	rec := signedIn(t, mounted(limit), authtest.Token{TenantID: otherTenant, Roles: []string{demoRole}}, http.MethodGet, "/v1/items")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
}
