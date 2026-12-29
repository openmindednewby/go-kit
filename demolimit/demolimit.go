// Package demolimit keeps a shared demo login inside named demo tenants and a list of allowed routes; everything else is refused.
package demolimit

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/httpx/problem"
)

const (
	refusedType  = "/problems/demo_account"
	refusedTitle = "The demo account cannot do this"
)

// ErrConfig reports a Config that New refuses.
var ErrConfig = errors.New("demolimit: invalid config")

// Config names the demo login's role, the tenants it may act in and its allowed routes as "METHOD /path" http.ServeMux patterns.
type Config struct {
	Role    string
	Tenants []string
	Routes  []string
}

// Limit decides which requests of the demo login pass.
type Limit struct {
	role    string
	tenants []string
	routes  []string
}

// New returns ErrConfig for a missing role, a role with space around it, or a route without a method or that does not parse; no tenants refuses the demo login everywhere.
func New(cfg Config) (*Limit, error) {
	if strings.TrimSpace(cfg.Role) == "" {
		return nil, fmt.Errorf("%w: a role is required", ErrConfig)
	}
	if strings.TrimSpace(cfg.Role) != cfg.Role {
		return nil, fmt.Errorf("%w: role %q has space around it", ErrConfig, cfg.Role)
	}
	parsed := http.NewServeMux()
	for _, pattern := range cfg.Routes {
		if err := checkRoute(parsed, pattern); err != nil {
			return nil, err
		}
	}
	return &Limit{role: cfg.Role, tenants: slices.Clone(cfg.Tenants), routes: slices.Clone(cfg.Routes)}, nil
}

// Middleware answers 403 demo_account to the demo login outside its tenants or routes and to a request without claims or without any role.
// Mount it after auth.Middleware on the innermost route: it sees only the pattern of the last router before it, never a router behind it
// or a prefix that http.StripPrefix removed. Never reuse a listed pattern under a stripped prefix: the demo login would pass there too.
func (l *Limit) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.ClaimsFromContext(r.Context())
		if !ok || len(claims.Roles) == 0 || (slices.Contains(claims.Roles, l.role) && !l.allows(claims, r)) {
			problem.Write(w, problem.Details{Type: refusedType, Title: refusedTitle, Status: http.StatusForbidden})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *Limit) allows(claims auth.Claims, r *http.Request) bool {
	if claims.TenantID == "" || !slices.Contains(l.tenants, claims.TenantID) {
		return false
	}
	return slices.Contains(l.routes, r.Pattern)
}

func checkRoute(parsed *http.ServeMux, pattern string) (err error) {
	if method, _, found := strings.Cut(pattern, " "); !found || method == "" {
		return fmt.Errorf("%w: route %q names no method", ErrConfig, pattern)
	}
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("%w: route %q: %v", ErrConfig, pattern, cause)
		}
	}()
	parsed.Handle(pattern, http.NotFoundHandler())
	return nil
}
