package kctest

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP is defined on HMAC-SHA1
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
)

const (
	Image        = "quay.io/keycloak/keycloak:26.4"
	dataDir      = "/opt/keycloak/data"
	startTimeout = 150 * time.Second
	totpPeriod   = 30
	totpModulo   = 1000000
)

var errTokenRefused = errors.New("kctest: token request refused")

type Login struct {
	ClientID     string
	ClientSecret string
	Username     string
	Password     string
	TOTPSecret   string
	RedirectURI  string
	ACR          string
}

type Realm struct {
	base   string
	name   string
	issuer string
	client *http.Client
	mu     sync.Mutex
	used   map[string]map[int64]bool
}

// Start runs Keycloak in Docker with the realm export imported and waits until the realm answers.
func Start(t testing.TB, realmExportPath string) *Realm {
	t.Helper()
	if testing.Short() {
		t.Skip("kctest: Keycloak realm test skipped in -short")
	}
	export, err := os.ReadFile(filepath.Clean(realmExportPath))
	if err != nil {
		t.Fatalf("kctest: read realm export: %v", err)
	}
	var head struct {
		Realm string `json:"realm"`
	}
	if err = json.Unmarshal(export, &head); err != nil || head.Realm == "" {
		t.Fatalf("kctest: realm export has no realm name: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()
	container := "gokit-kc-" + randomSuffix(t)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", container).Run() })
	docker(ctx, t, nil, "create", "--name", container, "-p", "127.0.0.1::8080", Image, "start-dev", "--import-realm")
	docker(ctx, t, realmTar(t, export), "cp", "-", container+":"+dataDir)
	docker(ctx, t, nil, "start", container)
	port := docker(ctx, t, nil, "port", container, "8080/tcp")
	r := &Realm{base: "http://127.0.0.1:" + port[strings.LastIndex(port, ":")+1:], name: head.Realm, client: &http.Client{Timeout: 5 * time.Second}, used: map[string]map[int64]bool{}}
	r.issuer = r.waitForIssuer(ctx, t, container)
	return r
}

func (r *Realm) Issuer() string { return r.issuer }

func (r *Realm) JWKSURL() string { return r.realmURL() + "/protocol/openid-connect/certs" }

// Token returns an access token for the login, failing the test when Keycloak refuses it.
func (r *Realm) Token(t testing.TB, login Login) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token, err := r.TryToken(ctx, login)
	if err != nil {
		t.Fatalf("kctest: %v", err)
	}
	return token
}

// TryToken runs the password grant (with a TOTP code when the login has a secret) and returns the access token.
func (r *Realm) TryToken(ctx context.Context, login Login) (string, error) {
	form := url.Values{"grant_type": {"password"}, "client_id": {login.ClientID}, "username": {login.Username}, "password": {login.Password}, "scope": {"openid"}}
	if login.TOTPSecret != "" {
		code, err := r.unusedCode(ctx, login.TOTPSecret)
		if err != nil {
			return "", err
		}
		form.Set("totp", code)
	}
	return r.requestToken(ctx, form, login.ClientSecret)
}

func (r *Realm) requestToken(ctx context.Context, form url.Values, clientSecret string) (string, error) {
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.realmURL()+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: %d %s", errTokenRefused, resp.StatusCode, body)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err = json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return out.AccessToken, nil
}

// TOTP returns the 6-digit RFC 6238 code (HMAC-SHA1, 30 s) for a raw secret at a time.
func TOTP(secret string, at time.Time) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix()/totpPeriod)) //nolint:gosec // Unix time after 1970 is positive
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%totpModulo)
}

func (r *Realm) unusedCode(ctx context.Context, secret string) (string, error) {
	for {
		now := clock.System{}.Now()
		if code, ok := r.claimStep(secret, now.Unix()/totpPeriod); ok {
			return code, nil
		}
		wait := time.Duration(totpPeriod-now.Unix()%totpPeriod) * time.Second
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (r *Realm) claimStep(secret string, current int64) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.used[secret] == nil {
		r.used[secret] = map[int64]bool{}
	}
	if r.used[secret][current] {
		return "", false
	}
	r.used[secret][current] = true
	return TOTP(secret, time.Unix(current*totpPeriod, 0)), true
}

func (r *Realm) realmURL() string { return r.base + "/realms/" + r.name }

func (r *Realm) waitForIssuer(ctx context.Context, t testing.TB, container string) string {
	t.Helper()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if issuer, ok := r.discover(ctx); ok {
			return issuer
		}
		select {
		case <-ctx.Done():
			logs, _ := exec.Command("docker", "logs", "--tail", "40", container).CombinedOutput()
			t.Fatalf("kctest: realm %s not ready within %s\n%s", r.name, startTimeout, logs)
		case <-ticker.C:
		}
	}
}

func (r *Realm) discover(ctx context.Context) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.realmURL()+"/.well-known/openid-configuration", nil)
	if err != nil {
		return "", false
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", false
	}
	defer func() { _ = resp.Body.Close() }()
	var doc struct {
		Issuer string `json:"issuer"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&doc) != nil {
		return "", false
	}
	return doc.Issuer, doc.Issuer != ""
}

func docker(ctx context.Context, t testing.TB, stdin io.Reader, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = stdin
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("kctest: docker %s: %v\n%s", args[0], err, out)
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

func realmTar(t testing.TB, export []byte) io.Reader {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	dir := &tar.Header{Name: "import/", Typeflag: tar.TypeDir, Mode: 0o755, Uid: 1000, Gid: 0}
	header := &tar.Header{Name: "import/realm.json", Mode: 0o644, Size: int64(len(export)), Uid: 1000, Gid: 0}
	if err := tw.WriteHeader(dir); err != nil {
		t.Fatalf("kctest: tar dir: %v", err)
	}
	if err := tw.WriteHeader(header); err != nil {
		t.Fatalf("kctest: tar header: %v", err)
	}
	if _, err := tw.Write(export); err != nil {
		t.Fatalf("kctest: tar body: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("kctest: tar close: %v", err)
	}
	return &buf
}

func randomSuffix(t testing.TB) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("kctest: random name: %v", err)
	}
	return fmt.Sprintf("%d-%s", os.Getpid(), hex.EncodeToString(b))
}
