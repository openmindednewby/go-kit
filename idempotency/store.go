package idempotency

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/openmindednewby/go-kit/pg"
)

var errNotStored = errors.New("idempotency: key not stored")

type Store struct {
	pool *pg.Pool
}

type storedKey struct {
	subject Subject
	route   string
	key     string
}

type response struct {
	status      int
	contentType string
	body        []byte
}

type stored struct {
	response
	requestHash []byte
	done        bool
}

type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func NewStore(pool *pg.Pool) *Store {
	return &Store{pool: pool}
}

// Prune deletes completed keys whose response was stored more than olderThan ago, by database time, and returns the count.
func (s *Store) Prune(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, "DELETE FROM idempotency_keys WHERE completed_at < now() - make_interval(secs => $1)", olderThan.Seconds())
	if err != nil {
		return 0, fmt.Errorf("idempotency: prune keys: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (s *Store) claim(ctx context.Context, k storedKey, hash []byte, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, "INSERT INTO idempotency_keys (tenant_id, user_sub, route, idem_key, request_hash) "+
		"VALUES ($1, $2, $3, $4, $5) ON CONFLICT (tenant_id, user_sub, route, idem_key) DO UPDATE SET claimed_at = now() "+
		"WHERE idempotency_keys.status_code IS NULL AND idempotency_keys.request_hash = EXCLUDED.request_hash "+
		"AND idempotency_keys.claimed_at < now() - make_interval(secs => $6)",
		k.subject.TenantID, k.subject.UserSub, k.route, k.key, hash, lease.Seconds())
	if err != nil {
		return false, fmt.Errorf("idempotency: claim key: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) complete(ctx context.Context, k storedKey, r response) error {
	_, err := s.pool.Exec(ctx, "UPDATE idempotency_keys SET status_code = $5, content_type = $6, response_body = $7, completed_at = now() "+
		"WHERE tenant_id = $1 AND user_sub = $2 AND route = $3 AND idem_key = $4",
		k.subject.TenantID, k.subject.UserSub, k.route, k.key, r.status, r.contentType, r.body)
	if err != nil {
		return fmt.Errorf("idempotency: store response: %w", err)
	}
	return nil
}

func (s *Store) release(ctx context.Context, k storedKey) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM idempotency_keys WHERE tenant_id = $1 AND user_sub = $2 AND route = $3 AND idem_key = $4 AND status_code IS NULL",
		k.subject.TenantID, k.subject.UserSub, k.route, k.key)
	if err != nil {
		return fmt.Errorf("idempotency: release key: %w", err)
	}
	return nil
}

func (s *Store) load(ctx context.Context, k storedKey) (stored, error) {
	var out stored
	var status *int32
	err := s.pool.QueryRow(ctx, "SELECT request_hash, status_code, content_type, COALESCE(response_body, ''::bytea) FROM idempotency_keys "+
		"WHERE tenant_id = $1 AND user_sub = $2 AND route = $3 AND idem_key = $4",
		k.subject.TenantID, k.subject.UserSub, k.route, k.key).Scan(&out.requestHash, &status, &out.contentType, &out.body)
	if err != nil {
		return stored{}, fmt.Errorf("%w: %w", errNotStored, err)
	}
	if status != nil {
		out.status, out.done = int(*status), true
	}
	return out, nil
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.body.Write(b)
}

func (r *recorder) code() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

func (r *recorder) flushTo(w http.ResponseWriter) {
	for name, values := range r.header {
		w.Header()[name] = values
	}
	w.WriteHeader(r.code())
	_, _ = w.Write(r.body.Bytes())
}
