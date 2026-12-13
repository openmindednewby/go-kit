package kctest_test

import (
	"context"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/kctest"
)

func TestTOTP_WithRFC6238Vector_ReturnsSixDigitCode(t *testing.T) {
	t.Parallel()
	at := time.Unix(59, 0).UTC()

	code := kctest.TOTP("12345678901234567890", at)

	if code != "287082" {
		t.Fatalf("TOTP = %q, want 287082", code)
	}
}

func TestStart_WithRealmExport_IssuesTokensTheVerifierAccepts(t *testing.T) {
	t.Parallel()
	realm := kctest.Start(t, "testdata/realm.json")
	withOTP := kctest.Login{ClientID: "kit-web", Username: "kit-user", Password: "kit-pass", TOTPSecret: "kit-otp-secret"}
	withoutOTP := kctest.Login{ClientID: "kit-web", Username: "kit-user", Password: "kit-pass"}
	verifier, err := auth.NewVerifier(auth.Config{Issuer: realm.Issuer(), Audience: "kit-api", JWKSURL: realm.JWKSURL()})
	if err != nil {
		t.Fatalf("auth.NewVerifier: %v", err)
	}

	claims, verifyErr := verifier.Verify(context.Background(), realm.Token(t, withOTP))
	_, refused := realm.TryToken(context.Background(), withoutOTP)

	if verifyErr != nil || claims.Subject == "" || claims.TenantID != "tenant-kit" {
		t.Fatalf("Verify = %+v (err %v), want a subject and tenant-kit", claims, verifyErr)
	}
	if refused == nil {
		t.Fatal("token without the OTP code was issued, want refused")
	}
}

func TestToken_WithSameOTPLoginTwiceInOnePeriod_IssuesBothTokens(t *testing.T) {
	t.Parallel()
	realm := kctest.Start(t, "testdata/realm.json")
	login := kctest.Login{ClientID: "kit-web", Username: "kit-user", Password: "kit-pass", TOTPSecret: "kit-otp-secret"}

	_, firstErr := realm.TryToken(context.Background(), login)
	_, secondErr := realm.TryToken(context.Background(), login)

	if firstErr != nil || secondErr != nil {
		t.Fatalf("TryToken twice = (%v, %v), want both tokens issued", firstErr, secondErr)
	}
}

func TestBrowserToken_WithOTPLogin_FillsLoginAndOTPForms(t *testing.T) {
	t.Parallel()
	realm := kctest.Start(t, "testdata/realm.json")
	withOTP := kctest.Login{ClientID: "kit-web", Username: "kit-user", Password: "kit-pass", TOTPSecret: "kit-otp-secret", RedirectURI: "http://127.0.0.1/kctest/callback"}
	withoutOTP := kctest.Login{ClientID: "kit-web", Username: "kit-user", Password: "kit-pass", RedirectURI: "http://127.0.0.1/kctest/callback"}
	verifier, err := auth.NewVerifier(auth.Config{Issuer: realm.Issuer(), Audience: "kit-api", JWKSURL: realm.JWKSURL()})
	if err != nil {
		t.Fatalf("auth.NewVerifier: %v", err)
	}

	claims, verifyErr := verifier.Verify(context.Background(), realm.BrowserToken(t, withOTP))
	_, refused := realm.TryBrowserToken(context.Background(), withoutOTP)

	if verifyErr != nil || claims.Subject == "" || claims.TenantID != "tenant-kit" {
		t.Fatalf("Verify = %+v (err %v), want a subject and tenant-kit", claims, verifyErr)
	}
	if refused == nil {
		t.Fatal("browser login stopped at the OTP form was issued a token, want refused")
	}
}
