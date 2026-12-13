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

	"golang.org/x/sync/singleflight"
)

const (
	jwksTimeout     = 5 * time.Second
	jwksRefetchWait = 30 * time.Second
	jwksBackoffMin  = time.Second
	jwksMaxBytes    = 1 << 20
	jwksFlight      = "jwks"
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
	cfg       Config
	flight    singleflight.Group
	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	nextFetch time.Time
	failures  int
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
	if s.cfg.JWKSURL != "" {
		s.refreshAsync(context.Background())
	}
	return s, nil
}

func (s *keyStore) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	k, due := s.cached(kid)
	if k != nil {
		return k, nil
	}
	if !due {
		return nil, fmt.Errorf("%w: unknown kid %q", ErrInvalidToken, kid)
	}
	select {
	case res := <-s.refreshAsync(ctx):
		if res.Err != nil {
			return nil, res.Err
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: jwks wait: %w", ErrInvalidToken, ctx.Err())
	}
	if k, _ = s.cached(kid); k != nil {
		return k, nil
	}
	return nil, fmt.Errorf("%w: unknown kid %q", ErrInvalidToken, kid)
}

func (s *keyStore) cached(kid string) (*rsa.PublicKey, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if k, ok := s.keys[kid]; ok {
		return k, false
	}
	return nil, s.cfg.JWKSURL != "" && !s.cfg.Clock.Now().Before(s.nextFetch)
}

func (s *keyStore) refreshAsync(ctx context.Context) <-chan singleflight.Result {
	detached := context.WithoutCancel(ctx)
	return s.flight.DoChan(jwksFlight, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(detached, jwksTimeout)
		defer cancel()
		keys, err := s.download(fetchCtx)
		s.store(keys, err)
		return nil, err
	})
}

func (s *keyStore) store(keys map[string]*rsa.PublicKey, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Clock.Now()
	if err != nil {
		s.failures++
		s.nextFetch = now.Add(backoff(s.failures))
		return
	}
	s.keys = keys
	s.failures = 0
	s.nextFetch = now.Add(jwksRefetchWait)
}

func backoff(failures int) time.Duration {
	d := jwksBackoffMin
	for i := 1; i < failures && d < jwksRefetchWait; i++ {
		d *= 2
	}
	return min(d, jwksRefetchWait)
}

func (s *keyStore) download(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.JWKSURL, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: jwks request: %w", err)
	}
	resp, err := s.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: jwks fetch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: jwks fetch: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, jwksMaxBytes))
	if err != nil {
		return nil, fmt.Errorf("auth: jwks read: %w", err)
	}
	return parseJWKS(body)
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
