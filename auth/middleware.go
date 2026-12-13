package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/openmindednewby/go-kit/httpx/problem"
	"github.com/openmindednewby/go-kit/tenant"
)

type claimsKey struct{}

func Middleware(v Verifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || raw == "" {
				unauthorized(w, "missing bearer token")
				return
			}
			c, err := v.Verify(r.Context(), raw)
			if err != nil {
				unauthorized(w, "invalid token")
				return
			}
			if c.TenantID == "" {
				unauthorized(w, "missing tenant claim")
				return
			}
			ctx := tenant.WithScope(context.WithValue(r.Context(), claimsKey{}, c), tenant.NewScope(c.TenantID))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func ClaimsFromContext(ctx context.Context) (Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(Claims)
	return c, ok
}

func unauthorized(w http.ResponseWriter, detail string) {
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	problem.Write(w, problem.Details{Title: "Unauthorized", Status: http.StatusUnauthorized, Detail: detail})
}
