package inbox

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/pg"
)

const (
	HeaderEventID   = "X-Event-Id"
	HeaderTimestamp = "X-Signature-Timestamp"
	HeaderSignature = "X-Signature"
)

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

func Migrations() fs.FS {
	return embed.FS{}
}

func Handler(s *Store, c Config, process func(context.Context, Event) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotImplemented)
	})
}
