package bff

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/openmindednewby/go-kit/clock"
)

const tokenRequestTimeout = 10 * time.Second

var (
	ErrInvalidStepUpConfig = errors.New("bff: invalid step-up config")
	ErrStepUpRefused       = errors.New("bff: step-up refused")
	ErrStepUpExpired       = errors.New("bff: step-up expired")
	ErrStepUpMismatch      = errors.New("bff: step-up belongs to another subject")
)

// StepUpConfig names the identity realm, the client allowed the direct grant, and how long a step-up lasts.
type StepUpConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	TTL          time.Duration
}

type StepUpRequest struct {
	Username string
	Password string
	OTP      string
}

// Grant is the step-up claim the BFF keeps in the session: whose it is and until when it counts.
type Grant struct {
	Subject   string
	ExpiresAt time.Time
}

// StepUp re-checks password and one-time code against the identity provider and issues a short-lived claim.
type StepUp struct {
	config StepUpConfig
	clock  clock.Clock
	client *http.Client
}

func NewStepUp(config StepUpConfig, clk clock.Clock) (*StepUp, error) {
	if config.TTL <= 0 || config.Issuer == "" || config.ClientID == "" {
		return nil, fmt.Errorf("%w: issuer, client id and a positive TTL are required", ErrInvalidStepUpConfig)
	}
	if clk == nil {
		clk = clock.System{}
	}
	return &StepUp{config: config, clock: clk, client: &http.Client{Timeout: tokenRequestTimeout}}, nil
}

// Grant runs the password + OTP direct grant; a wrong or reused code returns ErrStepUpRefused.
func (s *StepUp) Grant(ctx context.Context, request StepUpRequest) (Grant, error) {
	accessToken, err := s.requestToken(ctx, request)
	if err != nil {
		return Grant{}, err
	}
	subject, err := subjectOf(accessToken)
	if err != nil {
		return Grant{}, err
	}
	return Grant{Subject: subject, ExpiresAt: s.clock.Now().Add(s.config.TTL)}, nil
}

// Check accepts the claim only for its own subject and only before it expires.
func (s *StepUp) Check(grant Grant, subject string) error {
	if grant.Subject == "" || grant.Subject != subject {
		return ErrStepUpMismatch
	}
	if !s.clock.Now().Before(grant.ExpiresAt) {
		return ErrStepUpExpired
	}
	return nil
}

func (s *StepUp) requestToken(ctx context.Context, request StepUpRequest) (string, error) {
	form := url.Values{"grant_type": {"password"}, "client_id": {s.config.ClientID}, "username": {request.Username}, "password": {request.Password}, "totp": {request.OTP}, "scope": {"openid"}}
	if s.config.ClientSecret != "" {
		form.Set("client_secret", s.config.ClientSecret)
	}
	endpoint := strings.TrimSuffix(s.config.Issuer, "/") + "/protocol/openid-connect/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("bff: step-up request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("bff: step-up token endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
		return "", ErrStepUpRefused
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bff: step-up token endpoint answered %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("bff: step-up token response: %w", err)
	}
	return out.AccessToken, nil
}

func subjectOf(accessToken string) (string, error) {
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("%w: token endpoint returned no JWT", ErrStepUpRefused)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("bff: step-up token payload: %w", err)
	}
	var claims struct {
		Subject string `json:"sub"`
	}
	if err = json.Unmarshal(payload, &claims); err != nil || claims.Subject == "" {
		return "", fmt.Errorf("%w: token has no subject", ErrStepUpRefused)
	}
	return claims.Subject, nil
}
