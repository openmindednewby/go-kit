package telemetry

import (
	"encoding/json"
	"log/slog"
)

const RedactedText = "[redacted]"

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

func (Redacted[T]) LogValue() slog.Value { return slog.StringValue(RedactedText) }

func (Redacted[T]) String() string { return RedactedText }

func (Redacted[T]) MarshalJSON() ([]byte, error) { return json.Marshal(RedactedText) }
