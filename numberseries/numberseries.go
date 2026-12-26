// Package numberseries gives out numbers without gaps, for each tenant and series from 1 in each year.
package numberseries

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/tenant"
)

var (
	// ErrClockBack means that today is before the date of the last number; try later.
	ErrClockBack = errors.New("numberseries: the clock is before the last number")
	// ErrNoTransaction means that Take was called outside a transaction, where a number could be lost.
	ErrNoTransaction = errors.New("numberseries: a number is taken only inside a transaction")
	// ErrNoName means that the series has no name.
	ErrNoName = errors.New("numberseries: a series needs a name")
	// ErrMismatch means that the stored records do not match the numbers given out.
	ErrMismatch = errors.New("numberseries: records do not match the series")
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Number is one number of a year; Date is the day it was taken, as midnight UTC.
type Number struct {
	Year  int
	Value int64
	Date  time.Time
}

// Found is what the caller's own table holds of one series and year.
type Found struct{ Count, Highest int64 }

// Numbers gives out numbers; Zone decides which day and year it is, nil means UTC.
type Numbers struct {
	Clock clock.Clock
	Zone  *time.Location
}

// Migrations returns the goose SQL migration for platform.number_series and platform.number_series_years.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Take gives the next number inside the caller's transaction and holds the series until that ends; a rollback gives the number back.
// The date is read after the lock, so dates never fall while numbers rise. An error must roll the transaction back.
func (n Numbers) Take(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string) (Number, error) {
	current, err := hold(ctx, tx, scope, series)
	if err != nil {
		return Number{}, err
	}
	today := n.today()
	if today.Before(current.last.Date) {
		return Number{}, fmt.Errorf("%w: %s after %s", ErrClockBack, today.Format(time.DateOnly), current.last.Date.Format(time.DateOnly))
	}
	next := Number{Year: today.Year(), Value: 1, Date: today}
	if next.Year == current.last.Year {
		next.Value = current.last.Value + 1
	}
	done, err := tx.Exec(ctx, "UPDATE platform.number_series SET year = $3, last_number = $4, last_date = $5 "+
		"WHERE tenant_id = $1 AND series = $2 AND pg_current_xact_id()::text = $6", scope.ID(), series, next.Year, next.Value, next.Date, current.transaction)
	if err != nil {
		return Number{}, fmt.Errorf("numberseries: take %s: %w", series, err)
	}
	if done.RowsAffected() == 0 {
		return Number{}, ErrNoTransaction
	}
	if current.last.Value > 0 && current.last.Year != next.Year {
		return next, closeYear(ctx, tx, scope, series, current.last)
	}
	return next, nil
}

// Last returns the last number of a series and year, the zero Number when there is none.
func Last(ctx context.Context, db pg.Tx, scope tenant.Scope, series string, year int) (Number, error) {
	if scope.ID() == "" {
		return Number{}, tenant.ErrMissing
	}
	rows, err := db.Query(ctx, "SELECT year, last_number, last_date FROM platform.number_series WHERE tenant_id = $1 AND series = $2 AND year = $3 AND last_number > 0 "+
		"UNION ALL SELECT year, last_number, last_date FROM platform.number_series_years WHERE tenant_id = $1 AND series = $2 AND year = $3", scope.ID(), series, year)
	if err != nil {
		return Number{}, fmt.Errorf("numberseries: last of %s: %w", series, err)
	}
	defer rows.Close()
	var last Number
	for rows.Next() {
		if err := rows.Scan(&last.Year, &last.Value, &last.Date); err != nil {
			return Number{}, fmt.Errorf("numberseries: last of %s: %w", series, err)
		}
	}
	return last, rows.Err()
}

// Check compares the caller's records of a series and year with the numbers given out and returns ErrMismatch when one is missing or too many.
// It holds the series while count runs, so call it inside a transaction and let count read through the same one.
func Check(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, year int, count func() (Found, error)) error {
	if _, err := hold(ctx, tx, scope, series); err != nil {
		return err
	}
	last, err := Last(ctx, tx, scope, series, year)
	if err != nil {
		return err
	}
	found, err := count()
	if err != nil {
		return fmt.Errorf("numberseries: count %s: %w", series, err)
	}
	if found.Count != last.Value || found.Highest != last.Value {
		return fmt.Errorf("%w: %s of %d gave out %d numbers, found %d with the highest %d", ErrMismatch, series, year, last.Value, found.Count, found.Highest)
	}
	return nil
}

type held struct {
	last        Number
	transaction string
}

func hold(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string) (held, error) {
	if scope.ID() == "" {
		return held{}, tenant.ErrMissing
	}
	if series == "" {
		return held{}, ErrNoName
	}
	var one held
	var date *time.Time
	err := tx.QueryRow(ctx, "INSERT INTO platform.number_series (tenant_id, series) VALUES ($1, $2) "+
		"ON CONFLICT (tenant_id, series) DO UPDATE SET series = excluded.series RETURNING year, last_number, last_date, pg_current_xact_id()::text", scope.ID(), series).
		Scan(&one.last.Year, &one.last.Value, &date, &one.transaction)
	if err != nil {
		return held{}, fmt.Errorf("numberseries: hold %s: %w", series, err)
	}
	if date != nil {
		one.last.Date = *date
	}
	return one, nil
}

func closeYear(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, last Number) error {
	if _, err := tx.Exec(ctx, "INSERT INTO platform.number_series_years (tenant_id, series, year, last_number, last_date) VALUES ($1, $2, $3, $4, $5)",
		scope.ID(), series, last.Year, last.Value, last.Date); err != nil {
		return fmt.Errorf("numberseries: close %d of %s: %w", last.Year, series, err)
	}
	return nil
}

func (n Numbers) today() time.Time {
	zone := n.Zone
	if zone == nil {
		zone = time.UTC
	}
	year, month, day := n.Clock.Now().In(zone).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
