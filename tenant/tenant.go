package tenant

import (
	"context"
	"errors"
)

var ErrMissing = errors.New("tenant: missing tenant claim")

type Scope struct {
	id string
}

type scopeKey struct{}

func NewScope(id string) Scope { return Scope{id: id} }

func (s Scope) ID() string { return s.id }

func WithScope(ctx context.Context, s Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

func FromContext(ctx context.Context) (Scope, error) {
	s, ok := ctx.Value(scopeKey{}).(Scope)
	if !ok || s.id == "" {
		return Scope{}, ErrMissing
	}
	return s, nil
}
