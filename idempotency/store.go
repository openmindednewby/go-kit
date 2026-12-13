package idempotency

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/openmindednewby/go-kit/pg"
)

// MinPruneAge is the shortest retention Prune accepts; it stays far above any claim lease, so a running claim is never pruned.
const MinPruneAge = time.Hour

var (
	ErrRetentionTooShort = errors.New("idempotency: prune retention is under MinPruneAge")
	errNotStored         = errors.New("idempotency: key not stored")
)

type Store struct {
	pool *pg.Pool
}

type storedKey struct {
	subject Subject
	route   string
	key     string
}

type claimToken struct {
	storedKey
	version int64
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

// Prune deletes keys completed, or claimed and never completed, more than olderThan ago by database time, and returns the count.
func (s *Store) Prune(ctx context.Context, olderThan time.Duration) (int64, error) {
	if olderThan < MinPruneAge {
		return 0, fmt.Errorf("%w: %s", ErrRetentionTooShort, olderThan)
	}
	tag, err := s.pool.Exec(ctx, "DELETE FROM platform.idempotency_keys WHERE completed_at < now() - make_interval(secs => $1) "+
		"OR (status_code IS NULL AND claimed_at < now() - make_interval(secs => $1))", olderThan.Seconds())
	if err != nil {
		return 0, fmt.Errorf("idempotency: prune keys: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (s *Store) claim(ctx context.Context, k storedKey, hash []byte, lease time.Duration) (claimToken, bool, error) {
	token := claimToken{storedKey: k}
	err := s.pool.QueryRow(ctx, "INSERT INTO platform.idempotency_keys (tenant_id, user_sub, route, idem_key, request_hash) "+
		"VALUES ($1, $2, $3, $4, $5) ON CONFLICT (tenant_id, user_sub, route, idem_key) "+
		"DO UPDATE SET claimed_at = now(), claim_version = nextval('platform.idempotency_claim_version_seq') "+
		"WHERE idempotency_keys.status_code IS NULL AND idempotency_keys.request_hash = EXCLUDED.request_hash "+
		"AND idempotency_keys.claimed_at < now() - make_interval(secs => $6) RETURNING claim_version",
		k.subject.TenantID, k.subject.UserSub, k.route, k.key, hash, lease.Seconds()).Scan(&token.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return claimToken{}, false, nil
	}
	if err != nil {
		return claimToken{}, false, fmt.Errorf("idempotency: claim key: %w", err)
	}
	return token, true, nil
}

func (s *Store) complete(ctx context.Context, t claimToken, r response) error {
	tag, err := s.pool.Exec(ctx, "UPDATE platform.idempotency_keys SET status_code = $5, content_type = $6, response_body = $7, completed_at = now() "+
		"WHERE tenant_id = $1 AND user_sub = $2 AND route = $3 AND idem_key = $4 AND claim_version = $8 AND status_code IS NULL",
		t.subject.TenantID, t.subject.UserSub, t.route, t.key, r.status, r.contentType, r.body, t.version)
	if err != nil {
		return fmt.Errorf("idempotency: store response: %w", err)
	}
	logIfStale(ctx, tag.RowsAffected(), t, "complete")
	return nil
}

func (s *Store) release(ctx context.Context, t claimToken) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM platform.idempotency_keys WHERE tenant_id = $1 AND user_sub = $2 AND route = $3 AND idem_key = $4 "+
		"AND claim_version = $5 AND status_code IS NULL",
		t.subject.TenantID, t.subject.UserSub, t.route, t.key, t.version)
	if err != nil {
		return fmt.Errorf("idempotency: release key: %w", err)
	}
	logIfStale(ctx, tag.RowsAffected(), t, "release")
	return nil
}

func (s *Store) load(ctx context.Context, k storedKey) (stored, error) {
	var out stored
	var status *int32
	err := s.pool.QueryRow(ctx, "SELECT request_hash, status_code, content_type, COALESCE(response_body, ''::bytea) FROM platform.idempotency_keys "+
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

func logIfStale(ctx context.Context, affected int64, t claimToken, op string) {
	if affected == 0 {
		slog.WarnContext(ctx, "idempotency: stale claim write skipped, the key was reclaimed by a newer request",
			"op", op, "route", t.route, "claim_version", t.version)
	}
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
