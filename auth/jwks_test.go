package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/auth/authtest"
	"github.com/openmindednewby/go-kit/clock"
)

const (
	firstBackoff  = time.Second
	refetchWait   = 30 * time.Second
	blockedBudget = 2 * time.Second
)

var jwksStart = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

type jwksServer struct {
	requests atomic.Int32
	server   *httptest.Server
}

func newJWKSServer(t *testing.T, handle func(n int32, w http.ResponseWriter, r *http.Request)) *jwksServer {
	t.Helper()
	j := &jwksServer{}
	j.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handle(j.requests.Add(1), w, r)
	}))
	t.Cleanup(j.server.Close)
	return j
}

func jwksValid() authtest.Token {
	tok := valid()
	tok.ExpiresAt = jwksStart.Add(time.Hour)
	return tok
}

func urlVerifier(t *testing.T, url string, c clock.Clock) auth.Verifier {
	t.Helper()
	return verifier(t, auth.Config{Issuer: issuer, Audience: audience, JWKSURL: url, Clock: c})
}

func TestVerify_WithSlowJWKSRefetch_DoesNotBlockCachedKid(t *testing.T) {
	s := authtest.NewSigner(issuer)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	srv := newJWKSServer(t, func(n int32, w http.ResponseWriter, r *http.Request) {
		if n > 1 {
			once.Do(func() { close(started) })
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write(s.Keys().JWKS)
	})
	fake := &clock.Fake{At: jwksStart}
	v := urlVerifier(t, srv.server.URL, fake)
	cached := sign(t, s, jwksValid())
	if _, err := v.Verify(context.Background(), cached); err != nil {
		t.Fatalf("warm Verify: %v", err)
	}
	fake.Set(jwksStart.Add(refetchWait + time.Second))
	unknown := jwksValid()
	unknown.KeyID = "kid-rotated"
	unknownToken := sign(t, s, unknown)
	refetching := make(chan struct{})
	go func() {
		defer close(refetching)
		_, _ = v.Verify(context.Background(), unknownToken)
	}()
	t.Cleanup(func() { close(release); <-refetching })
	<-started
	result := make(chan error, 1)

	go func() { _, err := v.Verify(context.Background(), cached); result <- err }()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("cached Verify = %v", err)
		}
	case <-time.After(blockedBudget):
		t.Fatal("cached-kid Verify blocked behind the slow JWKS refetch")
	}
}

func TestVerify_WithCancelledCallerContext_DoesNotPoisonCache(t *testing.T) {
	s := authtest.NewSigner(issuer)
	srv := newJWKSServer(t, func(_ int32, w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(s.Keys().JWKS) })
	v := urlVerifier(t, srv.server.URL, &clock.Fake{At: jwksStart})
	token := sign(t, s, jwksValid())
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = v.Verify(cancelled, token)

	got, err := v.Verify(context.Background(), token)

	if err != nil || got.Subject != "user-1" {
		t.Fatalf("Verify after a cancelled caller = %+v, %v", got, err)
	}
}

func TestVerify_WithFailedFetchThenUnknownKid_RefetchesAfterBackoff(t *testing.T) {
	s := authtest.NewSigner(issuer)
	srv := newJWKSServer(t, func(n int32, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(s.Keys().JWKS)
	})
	fake := &clock.Fake{At: jwksStart}
	v := urlVerifier(t, srv.server.URL, fake)
	token := sign(t, s, jwksValid())
	if _, err := v.Verify(context.Background(), token); err == nil {
		t.Fatal("Verify during the failed fetch = nil error")
	}
	if _, err := v.Verify(context.Background(), token); err == nil || srv.requests.Load() != 1 {
		t.Fatalf("Verify inside backoff = %v after %d requests, want error after 1", err, srv.requests.Load())
	}
	fake.Set(jwksStart.Add(firstBackoff))

	got, err := v.Verify(context.Background(), token)

	if err != nil || got.Subject != "user-1" || srv.requests.Load() != 2 {
		t.Fatalf("Verify after backoff = %+v, %v after %d requests, want user-1 after 2", got, err, srv.requests.Load())
	}
}
