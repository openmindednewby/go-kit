package webhook_test

import (
	"errors"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/webhook"
)

var blankSecrets = [][]byte{nil, {}, []byte(" "), []byte(" \t\r\n ")}

func TestVerify_WithBlankSecretAndSignatureUnderThatKey_ReturnsNoSecret(t *testing.T) {
	t.Parallel()

	for _, blank := range blankSecrets {
		verifier := webhook.Verifier{Secret: blank, Window: 5 * time.Minute, Clock: &clock.Fake{At: signedAt}}

		err := verifier.Verify(webhook.Sign(blank, signedAt, body), body)

		if !errors.Is(err, webhook.ErrNoSecret) {
			t.Fatalf("Verify with secret %q = %v, want ErrNoSecret", blank, err)
		}
	}
}

func TestVerify_WithBlankSecret_StillMatchesInvalidVerifier(t *testing.T) {
	t.Parallel()
	verifier := webhook.Verifier{Secret: []byte{}, Window: 5 * time.Minute, Clock: &clock.Fake{At: signedAt}}

	err := verifier.Verify(webhook.Sign([]byte{}, signedAt, body), body)

	if !errors.Is(err, webhook.ErrInvalidVerifier) {
		t.Fatalf("Verify with empty secret = %v, want it to match ErrInvalidVerifier", err)
	}
}

func TestNewVerifier_WithBlankSecret_ReturnsNoSecret(t *testing.T) {
	t.Parallel()

	for _, blank := range blankSecrets {
		_, err := webhook.NewVerifier(blank, 5*time.Minute, &clock.Fake{At: signedAt})

		if !errors.Is(err, webhook.ErrNoSecret) {
			t.Fatalf("NewVerifier with secret %q = %v, want ErrNoSecret", blank, err)
		}
	}
}

func TestNewVerifier_WithValidSettings_ReturnsVerifierThatAccepts(t *testing.T) {
	t.Parallel()
	verifier, err := webhook.NewVerifier(secret, 5*time.Minute, &clock.Fake{At: signedAt})
	if err != nil {
		t.Fatalf("NewVerifier with secret %q = %v, want nil", secret, err)
	}

	err = verifier.Verify(handBuiltHeader(signedAt, body), body)

	if err != nil {
		t.Fatalf("Verify = %v, want nil", err)
	}
}

func TestValidate_WithSecretPaddedByWhitespace_ReturnsNil(t *testing.T) {
	t.Parallel()
	verifier := webhook.Verifier{Secret: []byte(" whsec-test-only "), Window: 5 * time.Minute, Clock: &clock.Fake{At: signedAt}}

	err := verifier.Validate()

	if err != nil {
		t.Fatalf("Validate with a non-blank secret = %v, want nil", err)
	}
}

func TestValidate_WithZeroWindowAndValidSecret_ReturnsInvalidVerifierNotNoSecret(t *testing.T) {
	t.Parallel()
	verifier := webhook.Verifier{Secret: secret, Window: 0, Clock: &clock.Fake{At: signedAt}}

	err := verifier.Validate()

	if !errors.Is(err, webhook.ErrInvalidVerifier) || errors.Is(err, webhook.ErrNoSecret) {
		t.Fatalf("Validate with zero window = %v, want ErrInvalidVerifier and not ErrNoSecret", err)
	}
}

func TestValidate_WithNilClockAndValidSecret_ReturnsInvalidVerifierNotNoSecret(t *testing.T) {
	t.Parallel()
	verifier := webhook.Verifier{Secret: secret, Window: 5 * time.Minute}

	err := verifier.Validate()

	if !errors.Is(err, webhook.ErrInvalidVerifier) || errors.Is(err, webhook.ErrNoSecret) {
		t.Fatalf("Validate with nil clock = %v, want ErrInvalidVerifier and not ErrNoSecret", err)
	}
}
