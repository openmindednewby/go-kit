package telemetrytest

import (
	"bytes"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/openmindednewby/go-kit/telemetry"
)

type Recorder struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	names []string
	attrs []string
}

func New() *Recorder { return &Recorder{} }

func (r *Recorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *Recorder) Logger() *slog.Logger {
	return telemetry.NewLogger(slog.NewJSONHandler(r, &slog.HandlerOptions{Level: slog.LevelDebug}), r)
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

func (r *Recorder) Record(name string, attributes map[string]string) {
	pairs := make([]string, 0, len(attributes))
	for k, v := range attributes {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names = append(r.names, name)
	r.attrs = append(r.attrs, pairs...)
}

func (r *Recorder) SpanNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.names...)
}

func (r *Recorder) SpanAttributes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.attrs...)
}
