// Package keycloakadmin manages the users of one tenant in one Keycloak realm through its admin REST API.
package keycloakadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/openmindednewby/go-kit/tenant"
)

const (
	timeout         = 10 * time.Second
	tenantAttribute = "tenant_id"
	invalidGrant    = "invalid_grant"
)

var (
	// ErrNotConfigured reports a call while no Keycloak URL is set.
	ErrNotConfigured = errors.New("keycloakadmin: not configured")
	// ErrUnknownUser reports a user id that does not exist in the caller's tenant.
	ErrUnknownUser = errors.New("keycloakadmin: unknown user")
	// ErrUserExists reports a new user whose email is already taken in the realm.
	ErrUserExists = errors.New("keycloakadmin: user already exists")
	// ErrWrongPassword reports a password change whose current password Keycloak refused.
	ErrWrongPassword = errors.New("keycloakadmin: wrong password")
	// ErrUnknownRole reports a role that is not one of Config.Roles.
	ErrUnknownRole = errors.New("keycloakadmin: unknown role")
)

// Config names the realm and a confidential client whose service account has manage-users, query-users and view-users.
// ChangePassword also needs direct access grants on that client. Roles are the only realm roles this package reads or sets.
type Config struct {
	URL          string
	Realm        string
	ClientID     string
	ClientSecret string
	Roles        []string
}

// Client limits every call to the users whose tenant_id attribute is the given scope's tenant.
// The realm must declare tenant_id in its user profile, editable by admins only, or Keycloak drops it.
type Client struct {
	cfg  Config
	http *http.Client
}

// New returns a Client; with an empty URL every call returns ErrNotConfigured.
func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: timeout}}
}

type statusError struct {
	step   string
	status int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("keycloakadmin: %s: status %d", e.step, e.status)
}

func hasStatus(err error, status int) bool {
	var refused *statusError
	return errors.As(err, &refused) && refused.status == status
}

type tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type session struct {
	client *Client
	token  string
}

type call struct {
	step     string
	method   string
	resource string
	body     any
	want     int
}

func (c *Client) open(ctx context.Context, scope tenant.Scope) (session, error) {
	if scope.ID() == "" {
		return session{}, tenant.ErrMissing
	}
	if c.cfg.URL == "" {
		return session{}, ErrNotConfigured
	}
	granted, err := c.grant(ctx, url.Values{"grant_type": {"client_credentials"}})
	return session{client: c, token: granted.AccessToken}, err
}

func (c *Client) grant(ctx context.Context, form url.Values) (tokens, error) {
	res, err := c.postForm(ctx, "token", form)
	if err != nil {
		return tokens{}, err
	}
	defer closeBody(res)
	var answer struct {
		tokens
		Error string `json:"error"`
	}
	decodeErr := json.NewDecoder(res.Body).Decode(&answer)
	if res.StatusCode == http.StatusUnauthorized && answer.Error == invalidGrant {
		return tokens{}, ErrWrongPassword
	}
	if res.StatusCode != http.StatusOK {
		return tokens{}, &statusError{step: "token", status: res.StatusCode}
	}
	if decodeErr != nil || answer.AccessToken == "" {
		return tokens{}, errors.New("keycloakadmin: token: no access token")
	}
	return answer.tokens, nil
}

func (c *Client) endGrant(ctx context.Context, granted tokens) error {
	res, err := c.postForm(ctx, "logout", url.Values{"refresh_token": {granted.RefreshToken}})
	if err != nil {
		return err
	}
	defer closeBody(res)
	if res.StatusCode != http.StatusNoContent {
		return &statusError{step: "logout", status: res.StatusCode}
	}
	return nil
}

func (c *Client) postForm(ctx context.Context, endpoint string, form url.Values) (*http.Response, error) {
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.realmURL("/realms/")+"/protocol/openid-connect/"+endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("keycloakadmin: %s: %w", endpoint, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("keycloakadmin: %s: %w", endpoint, err)
	}
	return res, nil
}

func (s session) do(ctx context.Context, c call, out any) (http.Header, error) {
	var body io.Reader
	if c.body != nil {
		raw, err := json.Marshal(c.body)
		if err != nil {
			return nil, fmt.Errorf("keycloakadmin: %s: %w", c.step, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, c.method, s.client.realmURL("/admin/realms/")+"/"+c.resource, body)
	if err != nil {
		return nil, fmt.Errorf("keycloakadmin: %s: %w", c.step, err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("keycloakadmin: %s: %w", c.step, err)
	}
	defer closeBody(res)
	if res.StatusCode != c.want {
		return nil, &statusError{step: c.step, status: res.StatusCode}
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			return nil, fmt.Errorf("keycloakadmin: %s: %w", c.step, err)
		}
	}
	return res.Header, nil
}

func (c *Client) realmURL(prefix string) string {
	return strings.TrimRight(c.cfg.URL, "/") + prefix + url.PathEscape(c.cfg.Realm)
}

func closeBody(res *http.Response) {
	_ = res.Body.Close()
}
