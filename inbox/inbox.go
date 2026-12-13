package inbox

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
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
	HeaderEventID    = "X-Event-Id"
	HeaderTimestamp  = "X-Signature-Timestamp"
	HeaderSignature  = "X-Signature"
	defaultWindow    = 5 * time.Minute
	retentionWindows = 3
	lockClass        = int32(0x1b0c)
	maxBodyLen       = 1 << 20
	maxLoggedIDLen   = 128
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

var errPrunedKey = errors.New("inbox: key signed before the prune watermark")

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

// Migrations returns the goose SQL migration for the platform.inbox_events table.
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
		err = s.receive(r.Context(), d, process)
		if errors.Is(err, errPrunedKey) {
			problem.Write(w, problem.Details{Status: http.StatusUnauthorized, Title: "Bad signature", Detail: "signature or timestamp is invalid"})
			return
		}
		if err != nil {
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

// Prune moves the provider's watermark to database now() minus 3x window and deletes keys signed before it; such keys never verify again.
func (s *Store) Prune(ctx context.Context, provider string, window time.Duration) (int64, error) {
	var deleted int64
	err := s.pool.InTx(ctx, func(tx pg.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1, hashtext($2))", lockClass, provider); err != nil {
			return fmt.Errorf("inbox: lock provider: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.inbox_watermarks (provider, pruned_before) VALUES ($1, now() - make_interval(secs => $2))
			ON CONFLICT (provider) DO UPDATE SET pruned_before = GREATEST(platform.inbox_watermarks.pruned_before, EXCLUDED.pruned_before)`,
			provider, (retentionWindows * window).Seconds()); err != nil {
			return fmt.Errorf("inbox: move watermark: %w", err)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM platform.inbox_events e USING platform.inbox_watermarks w
			WHERE e.provider = $1 AND w.provider = $1 AND e.signed_at < w.pruned_before`, provider)
		if err != nil {
			return fmt.Errorf("inbox: prune: %w", err)
		}
		deleted = tag.RowsAffected()
		return nil
	})
	return deleted, err
}

func (s *Store) receive(ctx context.Context, d delivery, process func(context.Context, Event) error) error {
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1, hashtext($2))", lockClass, d.event.Provider); err != nil {
			return fmt.Errorf("inbox: lock provider: %w", err)
		}
		var pruned bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM platform.inbox_watermarks WHERE provider = $1 AND $2 < pruned_before)",
			d.event.Provider, d.signed.at).Scan(&pruned); err != nil {
			return fmt.Errorf("inbox: read watermark: %w", err)
		}
		if pruned {
			return errPrunedKey
		}
		tag, err := tx.Exec(ctx, "INSERT INTO platform.inbox_events (provider, message_hash, event_id, signed_at) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING",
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
