package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/openmindednewby/go-kit/clock"
)

var (
	ErrBadSignature    = errors.New("webhook: bad signature")
	ErrStale           = errors.New("webhook: timestamp outside window")
	ErrInvalidVerifier = errors.New("webhook: invalid verifier")
	ErrNoSecret        = fmt.Errorf("%w: secret is empty or whitespace", ErrInvalidVerifier)
)

const (
	timestampKey = "t"
	signatureKey = "v1"
)

// Sign returns the header "t=<unix>,v1=<hex HMAC-SHA256 of "<unix>.<body>">".
func Sign(secret []byte, at time.Time, body []byte) string {
	unix := strconv.FormatInt(at.Unix(), 10)
	return timestampKey + "=" + unix + "," + signatureKey + "=" + hex.EncodeToString(mac(secret, unix, body))
}

// Verifier accepts a signed body only when a v1 signature matches and its timestamp is within Window of now.
type Verifier struct {
	Secret []byte
	Window time.Duration
	Clock  clock.Clock
}

// NewVerifier returns a Verifier, or ErrNoSecret / ErrInvalidVerifier so a consumer fails fast at startup.
func NewVerifier(secret []byte, window time.Duration, clk clock.Clock) (Verifier, error) {
	verifier := Verifier{Secret: secret, Window: window, Clock: clk}
	if err := verifier.Validate(); err != nil {
		return Verifier{}, err
	}
	return verifier, nil
}

// Validate returns ErrNoSecret for an empty or whitespace-only secret, ErrInvalidVerifier for a bad window or clock.
func (v Verifier) Validate() error {
	if len(bytes.TrimSpace(v.Secret)) == 0 {
		return ErrNoSecret
	}
	if v.Window <= 0 || v.Clock == nil {
		return ErrInvalidVerifier
	}
	return nil
}

func (v Verifier) Verify(header string, body []byte) error {
	if err := v.Validate(); err != nil {
		return err
	}
	unix, signatures, ok := parseHeader(header)
	if !ok {
		return ErrBadSignature
	}
	if !v.matchesAny(unix, signatures, body) {
		return ErrBadSignature
	}
	seconds, err := strconv.ParseInt(unix, 10, 64)
	if err != nil {
		return ErrBadSignature
	}
	age := v.Clock.Now().Sub(time.Unix(seconds, 0))
	if age > v.Window || age < -v.Window {
		return ErrStale
	}
	return nil
}

func (v Verifier) matchesAny(unix string, signatures [][]byte, body []byte) bool {
	expected := mac(v.Secret, unix, body)
	for _, signature := range signatures {
		if hmac.Equal(signature, expected) {
			return true
		}
	}
	return false
}

func parseHeader(header string) (string, [][]byte, bool) {
	var unix string
	var signatures [][]byte
	for part := range strings.SplitSeq(header, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			return "", nil, false
		}
		switch key {
		case timestampKey:
			if _, err := strconv.ParseInt(value, 10, 64); err != nil {
				return "", nil, false
			}
			unix = value
		case signatureKey:
			decoded, err := hex.DecodeString(value)
			if err != nil {
				return "", nil, false
			}
			signatures = append(signatures, decoded)
		}
	}
	return unix, signatures, unix != "" && len(signatures) > 0
}

func mac(secret []byte, unix string, body []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(unix))
	h.Write([]byte("."))
	h.Write(body)
	return h.Sum(nil)
}
