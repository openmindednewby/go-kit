package kctest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const maxLoginPages = 4

var (
	errLoginStuck = errors.New("kctest: browser login did not reach the redirect URI")
	formAction    = regexp.MustCompile(`<form[^>]*\saction="([^"]+)"`)
)

// BrowserToken returns an access token from the browser login, failing the test when Keycloak refuses it.
func (r *Realm) BrowserToken(t testing.TB, login Login) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	token, err := r.TryBrowserToken(ctx, login)
	if err != nil {
		t.Fatalf("kctest: %v", err)
	}
	return token
}

// TryBrowserToken runs the authorization code flow with PKCE, filling the login form and the OTP form, and returns the access token.
func (r *Realm) TryBrowserToken(ctx context.Context, login Login) (string, error) {
	if login.RedirectURI == "" {
		return "", fmt.Errorf("%w: login has no RedirectURI", errLoginStuck)
	}
	verifier := pkceVerifier()
	browser := r.browserClient(login.RedirectURI)
	resp, err := getPage(ctx, browser, r.authorizeURL(login, verifier))
	for page := 0; err == nil && page < maxLoginPages; page++ {
		if code, ok := callbackCode(resp, login.RedirectURI); ok {
			return r.exchangeCode(ctx, login, code, verifier)
		}
		var fields url.Values
		var action string
		if action, fields, err = r.nextForm(ctx, resp, login); err == nil {
			resp, err = postForm(ctx, browser, action, fields)
		}
	}
	if err != nil {
		return "", err
	}
	return "", errLoginStuck
}

func (r *Realm) browserClient(redirectURI string) *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Timeout: r.client.Timeout, Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.String(), redirectURI) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

func (r *Realm) authorizeURL(login Login, verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	query := url.Values{"client_id": {login.ClientID}, "redirect_uri": {login.RedirectURI}, "response_type": {"code"}, "scope": {"openid"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "state": {pkceVerifier()}}
	if login.ACR != "" {
		query.Set("acr_values", login.ACR)
	}
	return r.realmURL() + "/protocol/openid-connect/auth?" + query.Encode()
}

func (r *Realm) nextForm(ctx context.Context, page *loginPage, login Login) (string, url.Values, error) {
	match := formAction.FindStringSubmatch(page.body)
	switch {
	case match == nil:
		return "", nil, fmt.Errorf("%w: page %d has no form", errLoginStuck, page.status)
	case strings.Contains(page.body, `name="otp"`):
		if login.TOTPSecret == "" {
			return "", nil, fmt.Errorf("%w: OTP form shown and the login has no TOTPSecret", errLoginStuck)
		}
		code, err := r.unusedCode(ctx, login.TOTPSecret)
		return html.UnescapeString(match[1]), url.Values{"otp": {code}}, err
	case strings.Contains(page.body, `name="username"`):
		return html.UnescapeString(match[1]), url.Values{"username": {login.Username}, "password": {login.Password}}, nil
	default:
		return "", nil, fmt.Errorf("%w: unknown form at %s", errLoginStuck, match[1])
	}
}

func (r *Realm) exchangeCode(ctx context.Context, login Login, code, verifier string) (string, error) {
	return r.requestToken(ctx, url.Values{"grant_type": {"authorization_code"}, "client_id": {login.ClientID}, "code": {code},
		"redirect_uri": {login.RedirectURI}, "code_verifier": {verifier}}, login.ClientSecret)
}

type loginPage struct {
	status   int
	location string
	body     string
}

func getPage(ctx context.Context, browser *http.Client, target string) (*loginPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	return readPage(browser, req)
}

func postForm(ctx context.Context, browser *http.Client, target string, fields url.Values) (*loginPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(fields.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return readPage(browser, req)
}

func readPage(browser *http.Client, req *http.Request) (*loginPage, error) {
	resp, err := browser.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	return &loginPage{status: resp.StatusCode, location: resp.Header.Get("Location"), body: string(body)}, err
}

func callbackCode(page *loginPage, redirectURI string) (string, bool) {
	if page.location == "" || !strings.HasPrefix(page.location, redirectURI) {
		return "", false
	}
	parsed, err := url.Parse(page.location)
	if err != nil {
		return "", false
	}
	code := parsed.Query().Get("code")
	return code, code != ""
}

func pkceVerifier() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
