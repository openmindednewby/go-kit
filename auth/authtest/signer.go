package authtest

import (
	"errors"
	"time"

	"github.com/openmindednewby/go-kit/auth"
)

var ErrNotImplemented = errors.New("authtest: not implemented")

type Token struct {
	Issuer     string
	Audience   string
	Subject    string
	TenantID   string
	OmitTenant bool
	Roles      []string
	ACR        string
	AuthTime   time.Time
	ExpiresAt  time.Time
	Alg        string
	KeyID      string
}

type Signer struct {
	issuer string
}

func NewSigner(issuer string) *Signer { return &Signer{issuer: issuer} }

func (s *Signer) Issuer() string { return s.issuer }

func (s *Signer) Keys() auth.KeySet { return auth.KeySet{} }

func (s *Signer) Sign(Token) (string, error) { return "", ErrNotImplemented }
