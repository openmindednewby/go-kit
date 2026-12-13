package inbox

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/httpx/problem"
	"github.com/openmindednewby/go-kit/pg"
)

const (
	HeaderEventID   = "X-Event-Id"
	HeaderTimestamp = "X-Signature-Timestamp"
	HeaderSignature = "X-Signature"
	defaultWindow   = 5 * time.Minute
	maxBodyLen      = 1 << 20
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Config struct {
	Provider string
	Secret   []byte
	Clock    clock.Clock
	Window   time.Duration
}

type Event struct {
	Provider string
	ID       string
	Body     []byte
}

type Store struct {
	pool *pg.Pool
}

func NewStore(pool *pg.Pool) *Store {
	return &Store{pool: pool}
}

// Migrations returns the goose SQL migration for the inbox_events table.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Handler verifies the HMAC over "timestamp.body" inside the window, then runs process once per (provider, signed body hash).
func Handler(s *Store, c Config, process func(context.Context, Event) error) http.Handler {
	if c.Clock == nil {
		c.Clock = clock.System{}
	}
	if c.Window <= 0 {
		c.Window = defaultWindow
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyLen))
		if err != nil {
			problem.Write(w, problem.Details{Status: http.StatusRequestEntityTooLarge, Title: "Request body too large"})
			return
		}
		if !c.verify(r.Header, body) {
			problem.Write(w, problem.Details{Status: http.StatusUnauthorized, Title: "Bad signature", Detail: "signature or timestamp is invalid"})
			return
		}
		id := r.Header.Get(HeaderEventID)
		if id == "" {
			problem.Write(w, problem.Details{Status: http.StatusBadRequest, Title: "Event id required"})
			return
		}
		if err := s.receive(r.Context(), Event{Provider: c.Provider, ID: id, Body: body}, process); err != nil {
			problem.Write(w, problem.Details{Status: http.StatusInternalServerError, Title: "Event not processed"})
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func (c Config) verify(h http.Header, body []byte) bool {
	raw := h.Get(HeaderTimestamp)
	sent, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || len(c.Secret) == 0 {
		return false
	}
	age := c.Clock.Now().Sub(time.Unix(sent, 0))
	if age > c.Window || age < -c.Window {
		return false
	}
	got, err := hex.DecodeString(h.Get(HeaderSignature))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, c.Secret)
	_, _ = mac.Write([]byte(raw + "."))
	_, _ = mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

func (s *Store) receive(ctx context.Context, e Event, process func(context.Context, Event) error) error {
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, "INSERT INTO inbox_events (provider, body_hash, event_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
			e.Provider, bodyHash(e.Body), e.ID)
		if err != nil {
			return fmt.Errorf("inbox: record event: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return process(ctx, e)
	})
}

func bodyHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
