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
	"log/slog"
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
	pruneMargin     = time.Minute
	maxBodyLen      = 1 << 20
	maxLoggedIDLen  = 128
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Config struct {
	Provider string
	Secret   []byte
	Clock    clock.Clock
	Window   time.Duration
	// BodyEventID reads the provider's event id from the signed body; nil leaves Event.ID empty.
	BodyEventID func(body []byte) string
	Logger      *slog.Logger
}

type Event struct {
	Provider string
	ID       string
	Body     []byte
}

type signedMessage struct {
	key string
	at  time.Time
}

type delivery struct {
	event  Event
	signed signedMessage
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

// Handler verifies the HMAC over "timestamp.body" inside the window, then runs process once per (provider, signed message hash).
func Handler(s *Store, c Config, process func(context.Context, Event) error) http.Handler {
	if c.Clock == nil {
		c.Clock = clock.System{}
	}
	if c.Window <= 0 {
		c.Window = defaultWindow
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyLen))
		if err != nil {
			problem.Write(w, problem.Details{Status: http.StatusRequestEntityTooLarge, Title: "Request body too large"})
			return
		}
		signed, ok := c.verify(r.Header, body)
		if !ok {
			problem.Write(w, problem.Details{Status: http.StatusUnauthorized, Title: "Bad signature", Detail: "signature or timestamp is invalid"})
			return
		}
		d := delivery{event: Event{Provider: c.Provider, ID: c.eventID(body), Body: body}, signed: signed}
		c.Logger.InfoContext(r.Context(), "inbox: event received", "provider", c.Provider, "event_id", d.event.ID,
			"unsigned_header_event_id", truncate(r.Header.Get(HeaderEventID)))
		s.prune(r.Context(), c, c.Clock.Now().Add(-c.Window-pruneMargin))
		if err := s.receive(r.Context(), d, process); err != nil {
			problem.Write(w, problem.Details{Status: http.StatusInternalServerError, Title: "Event not processed"})
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func (c Config) verify(h http.Header, body []byte) (signedMessage, bool) {
	raw := h.Get(HeaderTimestamp)
	sent, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || len(c.Secret) == 0 {
		return signedMessage{}, false
	}
	at := time.Unix(sent, 0)
	age := c.Clock.Now().Sub(at)
	if age > c.Window || age < -c.Window {
		return signedMessage{}, false
	}
	got, err := hex.DecodeString(h.Get(HeaderSignature))
	if err != nil {
		return signedMessage{}, false
	}
	mac := hmac.New(sha256.New, c.Secret)
	_, _ = mac.Write([]byte(raw + "."))
	_, _ = mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return signedMessage{}, false
	}
	return signedMessage{key: messageHash(raw, body), at: at}, true
}

func (c Config) eventID(body []byte) string {
	if c.BodyEventID == nil {
		return ""
	}
	return c.BodyEventID(body)
}

func (s *Store) prune(ctx context.Context, c Config, before time.Time) {
	if _, err := s.pool.Exec(ctx, "DELETE FROM inbox_events WHERE provider = $1 AND signed_at < $2", c.Provider, before); err != nil {
		c.Logger.WarnContext(ctx, "inbox: prune failed", "provider", c.Provider, "error", err)
	}
}

func (s *Store) receive(ctx context.Context, d delivery, process func(context.Context, Event) error) error {
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, "INSERT INTO inbox_events (provider, message_hash, event_id, signed_at) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING",
			d.event.Provider, d.signed.key, d.event.ID, d.signed.at)
		if err != nil {
			return fmt.Errorf("inbox: record event: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return process(ctx, d.event)
	})
}

func messageHash(timestamp string, body []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(timestamp + "."))
	_, _ = h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func truncate(id string) string {
	if len(id) <= maxLoggedIDLen {
		return id
	}
	return id[:maxLoggedIDLen]
}
