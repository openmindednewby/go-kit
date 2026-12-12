package telemetrytest

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
)

type Recorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func New() *Recorder { return &Recorder{} }

func (r *Recorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *Recorder) Logger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(r, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func (r *Recorder) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := strings.TrimSpace(r.buf.String())
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func (r *Recorder) Record(string, map[string]string) {}

func (r *Recorder) SpanNames() []string { return nil }

func (r *Recorder) SpanAttributes() []string { return nil }
