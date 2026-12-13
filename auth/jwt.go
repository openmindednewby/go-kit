package auth

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

const algRS256 = "RS256"

type header struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type audience []string

func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

type realmAccess struct {
	Roles []string `json:"roles"`
}

type rawClaims struct {
	Sub         string      `json:"sub"`
	Iss         string      `json:"iss"`
	Aud         audience    `json:"aud"`
	Exp         int64       `json:"exp"`
	TenantID    string      `json:"tenant_id"`
	ACR         string      `json:"acr"`
	AuthTime    int64       `json:"auth_time"`
	RealmAccess realmAccess `json:"realm_access"`
	Roles       []string    `json:"roles"`
}

type token struct {
	header    header
	claims    rawClaims
	signed    string
	signature []byte
}

func parse(raw string) (token, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return token{}, fmt.Errorf("%w: malformed", ErrInvalidToken)
	}
	var tok token
	if err := decodeSegment(parts[0], &tok.header); err != nil {
		return token{}, err
	}
	if tok.header.Alg != algRS256 {
		return token{}, fmt.Errorf("%w: alg %q not allowed", ErrInvalidToken, tok.header.Alg)
	}
	if err := decodeSegment(parts[1], &tok.claims); err != nil {
		return token{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return token{}, fmt.Errorf("%w: signature encoding", ErrInvalidToken)
	}
	tok.signed, tok.signature = parts[0]+"."+parts[1], sig
	return tok, nil
}

func (t token) verifySignature(key *rsa.PublicKey) error {
	sum := sha256.Sum256([]byte(t.signed))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], t.signature); err != nil {
		return fmt.Errorf("%w: signature", ErrInvalidToken)
	}
	return nil
}

func decodeSegment(seg string, into any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return fmt.Errorf("%w: segment encoding", ErrInvalidToken)
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("%w: segment json", ErrInvalidToken)
	}
	return nil
}
