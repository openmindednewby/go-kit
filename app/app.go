package app

import (
	"context"
	"errors"
	"net/http"
	"time"
)

var ErrNotImplemented = errors.New("app: not implemented")

type Config struct {
	Addr       string
	Handler    http.Handler
	Grace      time.Duration
	OnShutdown []func(context.Context) error
}

func Run(context.Context, Config) error { return ErrNotImplemented }
