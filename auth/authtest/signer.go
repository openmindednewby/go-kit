package authtest

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"time"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/clock"
)

const (
	DefaultKeyID = "authtest-key"
	keyBits      = 2048
	defaultTTL   = 5 * time.Minute
)

type Token struct {
	Issuer        string
	Audience      string
	Subject       string
	TenantID      string
	OmitTenant    bool
	Roles         []string
	TopLevelRoles bool
	ACR           string
	AuthTime      time.Time
	ExpiresAt     time.Time
	Alg           string
	KeyID         string
}

type Signer struct {
	issuer string
	key    *rsa.PrivateKey
	err    error
	clock  clock.Clock
}

func NewSigner(issuer string) *Signer {
	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	return &Signer{issuer: issuer, key: key, err: err, clock: clock.System{}}
}

func (s *Signer) Issuer() string { return s.issuer }

func (s *Signer) Keys() auth.KeySet {
	if s.err != nil {
		return auth.KeySet{}
	}
	enc := base64.RawURLEncoding
	set := map[string][]map[string]string{"keys": {{
		"kty": "RSA", "kid": DefaultKeyID, "alg": "RS256", "use": "sig",
		"n": enc.EncodeToString(s.key.N.Bytes()), "e": enc.EncodeToString(big.NewInt(int64(s.key.E)).Bytes()),
	}}}
	b, _ := json.Marshal(set)
	return auth.KeySet{JWKS: b}
}

func (s *Signer) Sign(t Token) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	alg, kid := orDefault(t.Alg, "RS256"), orDefault(t.KeyID, DefaultKeyID)
	head, err := segment(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	body, err := segment(s.claims(t))
	if err != nil {
		return "", err
	}
	signed := head + "." + body
	sig, err := s.signature(alg, signed)
	if err != nil {
		return "", err
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (s *Signer) claims(t Token) map[string]any {
	exp := t.ExpiresAt
	if exp.IsZero() {
		exp = s.clock.Now().Add(defaultTTL)
	}
	c := map[string]any{"iss": orDefault(t.Issuer, s.issuer), "aud": t.Audience, "sub": t.Subject, "exp": exp.Unix(),
		"iat": s.clock.Now().Unix(), "realm_access": map[string][]string{"roles": t.Roles}}
	if t.TopLevelRoles {
		delete(c, "realm_access")
		c["roles"] = t.Roles
	}
	if !t.OmitTenant {
		c["tenant_id"] = t.TenantID
	}
	if t.ACR != "" {
		c["acr"] = t.ACR
	}
	if !t.AuthTime.IsZero() {
		c["auth_time"] = t.AuthTime.Unix()
	}
	return c
}

func (s *Signer) signature(alg, signed string) ([]byte, error) {
	switch alg {
	case "none":
		return nil, nil
	case "HS256":
		mac := hmac.New(sha256.New, s.key.N.Bytes())
		mac.Write([]byte(signed))
		return mac.Sum(nil), nil
	}
	sum := sha256.Sum256([]byte(signed))
	return rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
}

func segment(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
