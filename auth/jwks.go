package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"
)

const (
	jwksTimeout     = 5 * time.Second
	jwksRefetchWait = 30 * time.Second
	jwksMaxBytes    = 1 << 20
)

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type jwkSet struct {
	Keys []jwk `json:"keys"`
}

type keyStore struct {
	mu        sync.Mutex
	cfg       Config
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

func newKeyStore(cfg Config) (*keyStore, error) {
	s := &keyStore{cfg: cfg}
	switch {
	case len(cfg.Keys.JWKS) > 0:
		keys, err := parseJWKS(cfg.Keys.JWKS)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrConfig, err)
		}
		s.keys = keys
	case cfg.JWKSURL == "":
		return nil, fmt.Errorf("%w: Keys or JWKSURL is required", ErrConfig)
	}
	if s.cfg.HTTPClient == nil {
		s.cfg.HTTPClient = &http.Client{Timeout: jwksTimeout}
	}
	return s, nil
}

func (s *keyStore) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.keys[kid]; ok {
		return k, nil
	}
	if s.cfg.JWKSURL != "" && s.cfg.Clock.Now().Sub(s.fetchedAt) >= jwksRefetchWait {
		if err := s.fetch(ctx); err != nil {
			return nil, err
		}
		if k, ok := s.keys[kid]; ok {
			return k, nil
		}
	}
	return nil, fmt.Errorf("%w: unknown kid %q", ErrInvalidToken, kid)
}

func (s *keyStore) fetch(ctx context.Context) error {
	s.fetchedAt = s.cfg.Clock.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.JWKSURL, nil)
	if err != nil {
		return fmt.Errorf("auth: jwks request: %w", err)
	}
	resp, err := s.cfg.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("auth: jwks fetch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth: jwks fetch: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, jwksMaxBytes))
	if err != nil {
		return fmt.Errorf("auth: jwks read: %w", err)
	}
	keys, err := parseJWKS(body)
	if err != nil {
		return err
	}
	s.keys = keys
	return nil
}

func parseJWKS(b []byte) (map[string]*rsa.PublicKey, error) {
	var set jwkSet
	if err := json.Unmarshal(b, &set); err != nil {
		return nil, fmt.Errorf("auth: jwks json: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, errN := base64.RawURLEncoding.DecodeString(k.N)
		e, errE := base64.RawURLEncoding.DecodeString(k.E)
		if errN != nil || errE != nil {
			return nil, fmt.Errorf("auth: jwks key %q encoding", k.Kid)
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	return keys, nil
}
