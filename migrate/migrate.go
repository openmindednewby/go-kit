package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

const ApplicationName = "go-kit-migrate"

var (
	ErrNoMigrations = errors.New("migrate: no migrations")
)

func Up(ctx context.Context, migratorDSN string, migrations fs.FS) error {
	if migrations == nil {
		return ErrNoMigrations
	}
	files, err := fs.Glob(migrations, "*.sql")
	if err != nil || len(files) == 0 {
		return ErrNoMigrations
	}
	cfg, err := pgx.ParseConfig(migratorDSN)
	if err != nil {
		return fmt.Errorf("migrate: dsn: %w", err)
	}
	cfg.RuntimeParams["application_name"] = ApplicationName
	db := stdlib.OpenDB(*cfg)
	defer func() { _ = db.Close() }()
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("migrate: lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations, goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		return fmt.Errorf("migrate: provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate: up: %w", err)
	}
	return nil
}
