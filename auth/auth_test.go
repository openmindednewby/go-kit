package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/auth/authtest"
	"github.com/openmindednewby/go-kit/httpx/problem"
	"github.com/openmindednewby/go-kit/tenant"
)

const (
	issuer   = "https://kc.test/realms/finora-test"
	audience = "finora-api"
)

var authTime = time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)

func valid() authtest.Token {
	return authtest.Token{Audience: audience, Subject: "user-1", TenantID: "tenant-a", Roles: []string{"admin"}, ACR: "2", AuthTime: authTime}
}

func sign(t *testing.T, s *authtest.Signer, tok authtest.Token) string {
	t.Helper()
	raw, err := s.Sign(tok)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	return raw
}

func verifier(t *testing.T, cfg auth.Config) auth.Verifier {
	t.Helper()
	v, err := auth.NewVerifier(cfg)
	if err != nil {
		t.Fatalf("NewVerifier: %v", err)
	}
	return v
}

func TestVerify_WithValidToken_ReturnsClaims(t *testing.T) {
	s := authtest.NewSigner(issuer)
	v := verifier(t, auth.Config{Issuer: issuer, Audience: audience, Keys: s.Keys()})

	got, err := v.Verify(context.Background(), sign(t, s, valid()))

	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.Subject != "user-1" || got.TenantID != "tenant-a" || got.ACR != "2" || !got.AuthTime.Equal(authTime) ||
		len(got.Roles) != 1 || got.Roles[0] != "admin" || got.Issuer != issuer {
		t.Fatalf("claims = %+v", got)
	}
}

func TestVerify_WithBadToken_ReturnsErrInvalidToken(t *testing.T) {
	s := authtest.NewSigner(issuer)
	v := verifier(t, auth.Config{Issuer: issuer, Audience: audience, Keys: s.Keys()})
	edit := func(change func(*authtest.Token)) string {
		tok := valid()
		change(&tok)
		return sign(t, s, tok)
	}
	good := sign(t, s, valid())
	cases := map[string]string{
		"wrong aud":   edit(func(c *authtest.Token) { c.Audience = "other-api" }),
		"wrong iss":   edit(func(c *authtest.Token) { c.Issuer = "https://evil.test/realms/finora-test" }),
		"expired":     edit(func(c *authtest.Token) { c.ExpiresAt = time.Now().Add(-time.Second) }),
		"alg none":    edit(func(c *authtest.Token) { c.Alg = "none" }),
		"alg HS256":   edit(func(c *authtest.Token) { c.Alg = "HS256" }),
		"unknown kid": edit(func(c *authtest.Token) { c.KeyID = "kid-not-in-jwks" }),
		"tampered":    good[:len(good)-4] + "AAAA",
		"garbage":     "not.a.jwt",
		"empty":       "",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := v.Verify(context.Background(), raw)

			if !errors.Is(err, auth.ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestVerify_WithJWKSURL_UsesFetchedKeys(t *testing.T) {
	s := authtest.NewSigner(issuer)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(s.Keys().JWKS) }))
	t.Cleanup(jwks.Close)
	v := verifier(t, auth.Config{Issuer: issuer, Audience: audience, JWKSURL: jwks.URL})

	got, err := v.Verify(context.Background(), sign(t, s, valid()))

	if err != nil || got.Subject != "user-1" {
		t.Fatalf("Verify = %+v, %v", got, err)
	}
}

func TestNewVerifier_WithoutKeys_ReturnsError(t *testing.T) {
	cfg := auth.Config{Issuer: issuer, Audience: audience}

	_, err := auth.NewVerifier(cfg)

	if err == nil {
		t.Fatal("NewVerifier without keys succeeded")
	}
}

func serve(t *testing.T, header string) (*httptest.ResponseRecorder, auth.Claims, tenant.Scope) {
	t.Helper()
	s := authtest.NewSigner(issuer)
	v := verifier(t, auth.Config{Issuer: issuer, Audience: audience, Keys: s.Keys()})
	var claims auth.Claims
	var scope tenant.Scope
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		claims, _ = auth.ClaimsFromContext(r.Context())
		scope, _ = tenant.FromContext(r.Context())
	})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec := httptest.NewRecorder()
	if header == "sign-valid" {
		req.Header.Set("Authorization", "Bearer "+sign(t, s, valid()))
	}
	if header == "sign-no-tenant" {
		tok := valid()
		tok.OmitTenant = true
		req.Header.Set("Authorization", "Bearer "+sign(t, s, tok))
	}
	auth.Middleware(v)(next).ServeHTTP(rec, req)
	return rec, claims, scope
}

func TestMiddleware_WithValidToken_PassesClaimsAndScope(t *testing.T) {
	header := "sign-valid"

	rec, claims, scope := serve(t, header)

	if rec.Code != http.StatusOK || claims.Subject != "user-1" || scope.ID() != "tenant-a" {
		t.Fatalf("status %d claims %+v scope %q", rec.Code, claims, scope.ID())
	}
}

func TestMiddleware_WithoutTenantClaim_Returns401Problem(t *testing.T) {
	header := "sign-no-tenant"

	rec, _, _ := serve(t, header)

	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Content-Type") != problem.ContentType {
		t.Fatalf("status %d content-type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestMiddleware_WithoutBearer_Returns401Problem(t *testing.T) {
	header := ""

	rec, _, _ := serve(t, header)

	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("status %d www-authenticate %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func TestVerify_WithTopLevelRolesClaim_ReturnsRoles(t *testing.T) {
	s := authtest.NewSigner(valid().Issuer)
	tok := valid()
	tok.TopLevelRoles = true
	tok.Roles = []string{"finora-user"}

	claims, err := verifier(t, auth.Config{Issuer: tok.Issuer, Audience: tok.Audience, Keys: s.Keys()}).Verify(context.Background(), sign(t, s, tok))

	if err != nil || len(claims.Roles) != 1 || claims.Roles[0] != "finora-user" {
		t.Fatalf("Verify = %+v (err %v), want roles [finora-user] from the top-level roles claim", claims, err)
	}
}
