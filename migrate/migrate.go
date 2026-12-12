package migrate

import (
	"context"
	"errors"
	"io/fs"
)

var ErrNotImplemented = errors.New("migrate: not implemented")

func Up(context.Context, string, fs.FS) error { return ErrNotImplemented }
