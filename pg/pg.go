package pg

import (
	"context"
	"errors"
)

var ErrNotImplemented = errors.New("pg: not implemented")

type Pool struct{}

func Open(context.Context, string) (*Pool, error) { return nil, ErrNotImplemented }

func (p *Pool) Close() {}
