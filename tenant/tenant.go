package tenant

import (
	"context"
	"errors"
)

var (
	ErrMissing        = errors.New("tenant: missing tenant claim")
	ErrNotImplemented = errors.New("tenant: not implemented")
)

type Scope struct {
	id string
}

func NewScope(id string) Scope { return Scope{id: id} }

func (s Scope) ID() string { return s.id }

func FromContext(context.Context) (Scope, error) { return Scope{}, ErrNotImplemented }
