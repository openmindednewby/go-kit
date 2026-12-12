package telemetry

import "log/slog"

type SpanRecorder interface {
	Record(name string, attributes map[string]string)
}

type Setup struct {
	Logger *slog.Logger
	Spans  SpanRecorder
}

type Redacted[T any] struct {
	Value T
}

func Redact[T any](v T) Redacted[T] { return Redacted[T]{Value: v} }
