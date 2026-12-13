package webhook_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/webhook"
)

var (
	secret   = []byte("whsec-test-only")
	body     = []byte(`{"event_id":"evt-1","type":"applicant.reviewed"}`)
	signedAt = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
)

func handBuiltHeader(at time.Time, payload []byte) string {
	unix := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(unix + "." + string(payload)))
	return "t=" + unix + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func verifierAt(now time.Time) webhook.Verifier {
	return webhook.Verifier{Secret: secret, Window: 5 * time.Minute, Clock: &clock.Fake{At: now}}
}

func TestSign_WithKnownInputs_ReturnsTimestampAndHMACHeader(t *testing.T) {
	t.Parallel()
	want := handBuiltHeader(signedAt, body)

	header := webhook.Sign(secret, signedAt, body)

	if header != want {
		t.Fatalf("Sign = %q, want %q", header, want)
	}
}

func TestVerify_WithHandBuiltHeaderInsideWindow_Accepts(t *testing.T) {
	t.Parallel()
	verifier := verifierAt(signedAt.Add(4 * time.Minute))

	err := verifier.Verify(handBuiltHeader(signedAt, body), body)

	if err != nil {
		t.Fatalf("Verify = %v, want nil", err)
	}
}

func TestVerify_WithTamperedBody_ReturnsBadSignature(t *testing.T) {
	t.Parallel()
	verifier := verifierAt(signedAt)
	tampered := []byte(`{"event_id":"evt-1","type":"applicant.approved"}`)

	err := verifier.Verify(handBuiltHeader(signedAt, body), tampered)

	if !errors.Is(err, webhook.ErrBadSignature) {
		t.Fatalf("Verify tampered body = %v, want ErrBadSignature", err)
	}
}

func TestVerify_WithTimestampOutsideWindow_ReturnsStale(t *testing.T) {
	t.Parallel()
	nows := []time.Time{signedAt.Add(6 * time.Minute), signedAt.Add(-6 * time.Minute)}

	for _, now := range nows {
		err := verifierAt(now).Verify(handBuiltHeader(signedAt, body), body)

		if !errors.Is(err, webhook.ErrStale) {
			t.Fatalf("Verify at %s for a header signed at %s = %v, want ErrStale", now, signedAt, err)
		}
	}
}

func TestVerify_WithMalformedHeader_ReturnsBadSignature(t *testing.T) {
	t.Parallel()
	headers := []string{"", "t=abc,v1=00", "v1=00", "t=" + strconv.FormatInt(signedAt.Unix(), 10), "t=" + strconv.FormatInt(signedAt.Unix(), 10) + ",v1=zz"}

	for _, header := range headers {
		err := verifierAt(signedAt).Verify(header, body)

		if !errors.Is(err, webhook.ErrBadSignature) {
			t.Fatalf("Verify(%q) = %v, want ErrBadSignature", header, err)
		}
	}
}
