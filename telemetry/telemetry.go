package telemetry

type Redacted[T any] struct {
	Value T
}

func Redact[T any](v T) Redacted[T] { return Redacted[T]{Value: v} }
