package auth

import (
	"context"
	"errors"
	"net/http"
	"time"
)

var ErrNotImplemented = errors.New("auth: not implemented")

type Claims struct {
	Subject  string
	TenantID string
	Issuer   string
	Audience []string
	Roles    []string
	ACR      string
	AuthTime time.Time
}

type KeySet struct {
	JWKS []byte
}

type Config struct {
	Issuer   string
	Audience string
	JWKSURL  string
	Keys     KeySet
}

type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Claims, error)
}

func NewVerifier(Config) (Verifier, error) { return nil, ErrNotImplemented }

func Middleware(Verifier) func(http.Handler) http.Handler {
	return func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotImplemented)
		})
	}
}

func ClaimsFromContext(context.Context) (Claims, bool) { return Claims{}, false }
