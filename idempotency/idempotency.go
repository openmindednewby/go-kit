package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"

	"github.com/openmindednewby/go-kit/httpx/problem"
)

const (
	HeaderKey  = "Idempotency-Key"
	maxKeyLen  = 255
	maxBodyLen = 1 << 20

	DefaultLease  = 30 * time.Second
	finishTimeout = 5 * time.Second
)

var ErrUnguardedMoneyRoute = errors.New("idempotency: money-moving route without the idempotency middleware")

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Subject struct {
	TenantID string
	UserSub  string
}

type Options struct {
	Route    string
	Identity func(*http.Request) (Subject, bool)
	Lease    time.Duration
}

type Route struct {
	Pattern     string
	MoneyMoving bool
	Handler     http.Handler
}

type guarded struct {
	store *Store
	opts  Options
	next  http.Handler
}

// Migrations returns the goose SQL migration for the platform.idempotency_keys table.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Middleware runs next once per (tenant, user, route, Idempotency-Key) and replays the stored response after.
func Middleware(s *Store, o Options) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler { return &guarded{store: s, opts: o, next: next} }
}

// CheckRoutes returns ErrUnguardedMoneyRoute naming every money-moving route whose handler is not the middleware.
func CheckRoutes(routes []Route) error {
	var errs []error
	for _, r := range routes {
		if _, ok := r.Handler.(*guarded); r.MoneyMoving && !ok {
			errs = append(errs, fmt.Errorf("%w: %s", ErrUnguardedMoneyRoute, r.Pattern))
		}
	}
	return errors.Join(errs...)
}

func (g *guarded) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get(HeaderKey)
	if key == "" || len(key) > maxKeyLen {
		reject(w, http.StatusBadRequest, "Idempotency-Key required", "a money-moving route needs an Idempotency-Key header of 1 to 255 characters")
		return
	}
	subject, ok := g.identify(r)
	if !ok {
		reject(w, http.StatusUnauthorized, "Unauthenticated", "an idempotent request needs a tenant and a user")
		return
	}
	if g.store == nil {
		reject(w, http.StatusInternalServerError, "Idempotency store missing", "")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyLen))
	if err != nil {
		reject(w, http.StatusRequestEntityTooLarge, "Request body too large", "")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	hash := sha256.Sum256(body)
	k := storedKey{subject: subject, route: g.opts.Route, key: key}
	token, claimed, err := g.store.claim(r.Context(), k, hash[:], g.lease())
	if err != nil {
		reject(w, http.StatusInternalServerError, "Idempotency store unavailable", "")
		return
	}
	if !claimed {
		g.replay(w, r, k, hash[:])
		return
	}
	g.run(w, r, token)
}

func (g *guarded) identify(r *http.Request) (Subject, bool) {
	if g.opts.Identity == nil {
		return Subject{}, false
	}
	s, ok := g.opts.Identity(r)
	return s, ok && s.TenantID != "" && s.UserSub != ""
}

func (g *guarded) run(w http.ResponseWriter, r *http.Request, t claimToken) {
	rec := &recorder{header: http.Header{}}
	g.next.ServeHTTP(rec, r)
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), finishTimeout)
	defer cancel()
	if rec.code() >= http.StatusInternalServerError {
		_ = g.store.release(finishCtx, t)
	} else {
		_ = g.store.complete(finishCtx, t, response{status: rec.code(), contentType: rec.header.Get("Content-Type"), body: rec.body.Bytes()})
	}
	rec.flushTo(w)
}

func (g *guarded) lease() time.Duration {
	if g.opts.Lease > 0 {
		return g.opts.Lease
	}
	return DefaultLease
}

func (g *guarded) replay(w http.ResponseWriter, r *http.Request, k storedKey, hash []byte) {
	stored, err := g.store.load(r.Context(), k)
	switch {
	case err != nil:
		reject(w, http.StatusInternalServerError, "Idempotency store unavailable", "")
	case !bytes.Equal(stored.requestHash, hash):
		reject(w, http.StatusUnprocessableEntity, "Idempotency-Key reused", "this Idempotency-Key was used with a different request body")
	case !stored.done:
		reject(w, http.StatusConflict, "in-progress", "a request with this Idempotency-Key is still running; retry later")
	default:
		if stored.contentType != "" {
			w.Header().Set("Content-Type", stored.contentType)
		}
		w.WriteHeader(stored.status)
		_, _ = w.Write(stored.body)
	}
}

func reject(w http.ResponseWriter, status int, title, detail string) {
	problem.Write(w, problem.Details{Status: status, Title: title, Detail: detail})
}
