package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/openmindednewby/go-kit/clock"
)

var (
	ErrInvalidToken = errors.New("auth: invalid token")
	ErrConfig       = errors.New("auth: invalid config")
)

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
	Issuer     string
	Audience   string
	JWKSURL    string
	Keys       KeySet
	Clock      clock.Clock
	HTTPClient *http.Client
}

type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Claims, error)
}

type verifier struct {
	cfg  Config
	keys *keyStore
}

func NewVerifier(cfg Config) (Verifier, error) {
	if cfg.Issuer == "" || cfg.Audience == "" {
		return nil, fmt.Errorf("%w: issuer and audience are required", ErrConfig)
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.System{}
	}
	keys, err := newKeyStore(cfg)
	if err != nil {
		return nil, err
	}
	return &verifier{cfg: cfg, keys: keys}, nil
}

func (v *verifier) Verify(ctx context.Context, rawToken string) (Claims, error) {
	tok, err := parse(rawToken)
	if err != nil {
		return Claims{}, err
	}
	key, err := v.keys.key(ctx, tok.header.Kid)
	if err != nil {
		return Claims{}, err
	}
	if err := tok.verifySignature(key); err != nil {
		return Claims{}, err
	}
	return v.check(tok.claims)
}

func (v *verifier) check(c rawClaims) (Claims, error) {
	switch {
	case c.Iss != v.cfg.Issuer:
		return Claims{}, fmt.Errorf("%w: issuer", ErrInvalidToken)
	case !slices.Contains(c.Aud, v.cfg.Audience):
		return Claims{}, fmt.Errorf("%w: audience", ErrInvalidToken)
	case c.Exp == 0 || !v.cfg.Clock.Now().Before(time.Unix(c.Exp, 0)):
		return Claims{}, fmt.Errorf("%w: expired", ErrInvalidToken)
	case c.Sub == "":
		return Claims{}, fmt.Errorf("%w: subject", ErrInvalidToken)
	}
	out := Claims{Subject: c.Sub, TenantID: c.TenantID, Issuer: c.Iss, Audience: c.Aud, Roles: append(append([]string(nil), c.RealmAccess.Roles...), c.Roles...), ACR: c.ACR}
	if c.AuthTime > 0 {
		out.AuthTime = time.Unix(c.AuthTime, 0).UTC()
	}
	return out, nil
}
