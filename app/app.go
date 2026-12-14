package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

const (
	defaultGrace      = 30 * time.Second
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 120 * time.Second
)

var ErrNoHandler = errors.New("app: handler is required")

type Config struct {
	Addr       string
	Listener   net.Listener
	Handler    http.Handler
	Ready      *Readiness
	Grace      time.Duration
	DrainDelay time.Duration
	OnShutdown []func(context.Context) error
}

type Readiness struct {
	ready atomic.Bool
	done  atomic.Pointer[<-chan struct{}]
}

func (r *Readiness) Ready() bool { return r != nil && r.ready.Load() && !r.stopping() }

func (r *Readiness) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	if r.Ready() {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusServiceUnavailable)
}

func (r *Readiness) stopping() bool {
	done := r.done.Load()
	if done == nil {
		return false
	}
	select {
	case <-*done:
		return true
	default:
		return false
	}
}

func (r *Readiness) watch(done <-chan struct{}) {
	if r != nil {
		r.done.Store(&done)
	}
}

func (r *Readiness) set(v bool) {
	if r != nil {
		r.ready.Store(v)
	}
}

func Run(ctx context.Context, cfg Config) error {
	if cfg.Handler == nil {
		return ErrNoHandler
	}
	ln, err := listener(ctx, cfg)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: cfg.Handler, ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: readTimeout,
		WriteTimeout: writeTimeout, IdleTimeout: idleTimeout}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	cfg.Ready.watch(ctx.Done())
	cfg.Ready.set(true)
	select {
	case err := <-served:
		cfg.Ready.set(false)
		return err
	case <-ctx.Done():
	}
	cfg.Ready.set(false)
	return shutdown(context.WithoutCancel(ctx), srv, cfg, served)
}

func listener(ctx context.Context, cfg Config) (net.Listener, error) {
	if cfg.Listener != nil {
		return cfg.Listener, nil
	}
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp", cfg.Addr)
}

func shutdown(ctx context.Context, srv *http.Server, cfg Config, served <-chan error) error {
	grace := cfg.Grace
	if grace <= 0 {
		grace = defaultGrace
	}
	ctx, cancel := context.WithTimeout(ctx, grace)
	defer cancel()
	select {
	case <-time.After(cfg.DrainDelay):
	case <-ctx.Done():
	}
	errs := []error{srv.Shutdown(ctx)}
	if serveErr := <-served; !errors.Is(serveErr, http.ErrServerClosed) {
		errs = append(errs, serveErr)
	}
	for _, hook := range cfg.OnShutdown {
		errs = append(errs, hook(ctx))
	}
	return errors.Join(errs...)
}
