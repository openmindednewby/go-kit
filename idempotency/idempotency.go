package idempotency

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"

	"github.com/openmindednewby/go-kit/pg"
)

const HeaderKey = "Idempotency-Key"

var ErrUnguardedMoneyRoute = errors.New("idempotency: money-moving route without the idempotency middleware")

type Subject struct {
	TenantID string
	UserSub  string
}

type Options struct {
	Route    string
	Identity func(*http.Request) (Subject, bool)
}

type Route struct {
	Pattern     string
	MoneyMoving bool
	Handler     http.Handler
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

func Middleware(s *Store, o Options) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler { return next }
}

func CheckRoutes(routes []Route) error {
	return nil
}
