package app_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/app"
)

type running struct {
	ln      net.Listener
	ready   *app.Readiness
	cancel  context.CancelFunc
	done    chan error
	started chan struct{}
	release chan struct{}
}

func start(t *testing.T, grace time.Duration, hooks ...func(context.Context) error) *running {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{ln: ln, ready: &app.Readiness{}, cancel: cancel, done: make(chan error, 1),
		started: make(chan struct{}, 1), release: make(chan struct{})}
	t.Cleanup(func() { cancel(); closeOnce(r.release) })
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.started <- struct{}{}
		<-r.release
		w.WriteHeader(http.StatusOK)
	})
	cfg := app.Config{Listener: ln, Handler: handler, Grace: grace, Ready: r.ready, OnShutdown: hooks}
	go func() { r.done <- app.Run(ctx, cfg) }()
	waitFor(t, r.ready.Ready)
	return r
}

func (r *running) get(t *testing.T) chan int {
	t.Helper()
	status := make(chan int, 1)
	go func() {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+r.ln.Addr().String(), nil)
		if err != nil {
			status <- -1
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			status <- -1
			return
		}
		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()
	<-r.started
	return status
}

func closeOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond() {
		select {
		case <-deadline:
			t.Fatal("condition not met in 5s")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestRun_WhenCancelled_MarksNotReadyThenDrainsInFlight(t *testing.T) {
	var hookRan atomic.Bool
	r := start(t, 5*time.Second, func(context.Context) error { hookRan.Store(true); return nil })
	status := r.get(t)

	r.cancel()

	waitFor(t, func() bool { return !r.ready.Ready() })
	closeOnce(r.release)
	if got := <-status; got != http.StatusOK {
		t.Fatalf("in-flight status = %d, want 200", got)
	}
	if err := <-r.done; err != nil || !hookRan.Load() {
		t.Fatalf("Run = %v, hook ran %v; want nil, true", err, hookRan.Load())
	}
}

func TestRun_WhenDrainExceedsGrace_ReturnsDeadlineExceeded(t *testing.T) {
	r := start(t, 100*time.Millisecond)
	r.get(t)

	r.cancel()

	if err := <-r.done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run = %v, want DeadlineExceeded", err)
	}
}

func TestRun_WithoutHandler_ReturnsErrNoHandler(t *testing.T) {
	cfg := app.Config{Addr: "127.0.0.1:0"}

	err := app.Run(context.Background(), cfg)

	if !errors.Is(err, app.ErrNoHandler) {
		t.Fatalf("Run = %v, want ErrNoHandler", err)
	}
}

func TestReadiness_WhenNotReady_Returns503(t *testing.T) {
	ready := &app.Readiness{}
	rec := &statusRecorder{}

	ready.ServeHTTP(rec, nil)

	if rec.status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.status)
	}
}

type statusRecorder struct {
	status int
}

func (s *statusRecorder) Header() http.Header         { return http.Header{} }
func (s *statusRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (s *statusRecorder) WriteHeader(code int)        { s.status = code }

func TestRun_WhenCancelled_ReportsNotReadyBeforeCancelReturns(t *testing.T) {
	r := start(t, 5*time.Second)

	r.cancel()

	if r.ready.Ready() {
		t.Fatal("Ready() = true right after cancel, want false without waiting for Run")
	}
}
