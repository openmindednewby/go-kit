package telemetry

import (
	"context"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

const (
	TraceIDKey = "trace_id"
	tracerName = "github.com/openmindednewby/go-kit/telemetry"
)

// NewLogger returns a logger whose lines carry trace_id and whose Start spans feed spans (nil = none).
func NewLogger(inner slog.Handler, spans SpanRecorder) *slog.Logger {
	opts := []sdktrace.TracerProviderOption{sdktrace.WithSampler(sdktrace.AlwaysSample())}
	if spans != nil {
		opts = append(opts, sdktrace.WithSpanProcessor(recordingProcessor{spans: spans}))
	}
	provider := sdktrace.NewTracerProvider(opts...)
	return slog.New(&handler{inner: inner, tracer: provider.Tracer(tracerName)})
}

// FromSetup returns the setup's logger, or a JSON logger on stdout that feeds the setup's spans.
func FromSetup(s Setup) *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return NewLogger(slog.NewJSONHandler(os.Stdout, nil), s.Spans)
}

// Start opens a span on the logger's tracer; call the returned func to end it.
func Start(ctx context.Context, logger *slog.Logger, name string, attrs map[string]string) (context.Context, func()) {
	kv := make([]attribute.KeyValue, 0, len(attrs))
	for k, v := range attrs {
		kv = append(kv, attribute.String(k, v))
	}
	ctx, span := tracerOf(logger).Start(ctx, name, trace.WithAttributes(kv...))
	return ctx, func() { span.End() }
}

// TraceID returns the hex trace id of the span in ctx, or "" when there is none.
func TraceID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.HasTraceID() {
		return ""
	}
	return sc.TraceID().String()
}

func tracerOf(logger *slog.Logger) trace.Tracer {
	if h, ok := logger.Handler().(*handler); ok {
		return h.tracer
	}
	return noop.NewTracerProvider().Tracer(tracerName)
}

type handler struct {
	inner  slog.Handler
	tracer trace.Tracer
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	r.AddAttrs(slog.String(TraceIDKey, TraceID(ctx)))
	return h.inner.Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{inner: h.inner.WithAttrs(attrs), tracer: h.tracer}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{inner: h.inner.WithGroup(name), tracer: h.tracer}
}

type recordingProcessor struct {
	spans SpanRecorder
}

func (recordingProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) {}

func (p recordingProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	attrs := make(map[string]string, len(s.Attributes()))
	for _, kv := range s.Attributes() {
		attrs[string(kv.Key)] = kv.Value.String()
	}
	p.spans.Record(s.Name(), attrs)
}

func (recordingProcessor) Shutdown(context.Context) error { return nil }

func (recordingProcessor) ForceFlush(context.Context) error { return nil }
