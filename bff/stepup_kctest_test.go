package bff_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/bff"
	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/kctest"
)

const (
	stepUpTTL   = 5 * time.Minute
	kitSubject  = "kit-user-subject"
	kitUsername = "kit-user"
	kitPassword = "kit-pass"
	kitOTP      = "kit-otp-secret"
)

var grantedAt = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

func newStepUp(t *testing.T, issuer string, clk clock.Clock) *bff.StepUp {
	t.Helper()
	stepUp, err := bff.NewStepUp(bff.StepUpConfig{Issuer: issuer, ClientID: "kit-web", TTL: stepUpTTL}, clk)
	if err != nil {
		t.Fatalf("NewStepUp: %v", err)
	}
	return stepUp
}

func TestGrant_WithPasswordAndOTP_IssuesClaimForTTL(t *testing.T) {
	t.Parallel()
	realm := kctest.Start(t, "../kctest/testdata/realm.json")
	clk := &clock.Fake{At: time.Now().UTC()}
	stepUp := newStepUp(t, realm.Issuer(), clk)
	request := bff.StepUpRequest{Username: kitUsername, Password: kitPassword, OTP: kctest.TOTP(kitOTP, time.Now())}

	grant, err := stepUp.Grant(context.Background(), request)

	if err != nil || grant.Subject == "" || !grant.ExpiresAt.Equal(clk.Now().Add(stepUpTTL)) {
		t.Fatalf("Grant = %+v (err %v), want a subject and ExpiresAt now+5m", grant, err)
	}
}

func TestGrant_WithReusedOTPCode_RefusesSecondGrant(t *testing.T) {
	t.Parallel()
	realm := kctest.Start(t, "../kctest/testdata/realm.json")
	stepUp := newStepUp(t, realm.Issuer(), &clock.Fake{At: time.Now().UTC()})
	request := bff.StepUpRequest{Username: kitUsername, Password: kitPassword, OTP: kctest.TOTP(kitOTP, time.Now())}
	if _, err := stepUp.Grant(context.Background(), request); err != nil {
		t.Fatalf("first Grant: %v, want granted", err)
	}

	_, err := stepUp.Grant(context.Background(), request)

	if !errors.Is(err, bff.ErrStepUpRefused) {
		t.Fatalf("second Grant with the same code err = %v, want ErrStepUpRefused", err)
	}
}

func TestCheck_WithClaimInsideTTL_Accepts(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: grantedAt.Add(stepUpTTL - time.Second)}
	stepUp := newStepUp(t, "http://127.0.0.1:1/realms/kit", clk)
	grant := bff.Grant{Subject: kitSubject, ExpiresAt: grantedAt.Add(stepUpTTL)}

	err := stepUp.Check(grant, kitSubject)

	if err != nil {
		t.Fatalf("Check one second before expiry = %v, want nil", err)
	}
}

func TestCheck_WithClaimPastTTL_RefusesExpired(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: grantedAt.Add(stepUpTTL + time.Second)}
	stepUp := newStepUp(t, "http://127.0.0.1:1/realms/kit", clk)
	grant := bff.Grant{Subject: kitSubject, ExpiresAt: grantedAt.Add(stepUpTTL)}

	err := stepUp.Check(grant, kitSubject)

	if !errors.Is(err, bff.ErrStepUpExpired) {
		t.Fatalf("Check one second after expiry = %v, want ErrStepUpExpired", err)
	}
}

func TestCheck_WithClaimForOtherSubject_RefusesMismatch(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: grantedAt}
	stepUp := newStepUp(t, "http://127.0.0.1:1/realms/kit", clk)
	grant := bff.Grant{Subject: kitSubject, ExpiresAt: grantedAt.Add(stepUpTTL)}

	err := stepUp.Check(grant, "someone-else")

	if !errors.Is(err, bff.ErrStepUpMismatch) {
		t.Fatalf("Check for another subject = %v, want ErrStepUpMismatch", err)
	}
}

func TestNewStepUp_WithZeroTTL_ReturnsInvalidConfig(t *testing.T) {
	t.Parallel()
	config := bff.StepUpConfig{Issuer: "http://127.0.0.1:1/realms/kit", ClientID: "kit-web"}

	_, err := bff.NewStepUp(config, &clock.Fake{At: grantedAt})

	if !errors.Is(err, bff.ErrInvalidStepUpConfig) {
		t.Fatalf("NewStepUp without TTL err = %v, want ErrInvalidStepUpConfig", err)
	}
}
