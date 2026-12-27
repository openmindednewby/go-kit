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
	// ErrBelowGiven means that a correction names a number below one that was given out.
	ErrBelowGiven = errors.New("numberseries: a number above this one was given out")
	// ErrCorrection means that a correction lacks a reason or a person, or that its date is not in its year or is after today.
	ErrCorrection = errors.New("numberseries: the correction is not complete")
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

// Found is what the caller's own table holds of one series and year; Highest is 0 when it holds none.
type Found struct{ Count, Highest int64 }

// Numbers gives out numbers; Zone decides which day and year it is, nil means UTC.
type Numbers struct {
	Clock clock.Clock
	Zone  *time.Location
}

// Migrations returns the goose SQL migration for platform.number_series, its years and its corrections.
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
	next := Number{Date: n.today()}
	next.Year = next.Date.Year()
	stored, err := yearOf(ctx, tx, scope, series, next.Year)
	if err != nil {
		return Number{}, err
	}
	next.Value = stored.last.Value + 1
	for _, before := range []time.Time{current.date, stored.last.Date} {
		if next.Date.Before(before) {
			return Number{}, fmt.Errorf("%w: %s after %s", ErrClockBack, next.Date.Format(time.DateOnly), before.Format(time.DateOnly))
		}
	}
	return next, current.store(ctx, tx, scope, series, next.Date, storedYear{last: next, given: next.Value, noRecords: stored.noRecords})
}

// Last returns the last number of a series and year, the zero Number when there is none.
func Last(ctx context.Context, db pg.Tx, scope tenant.Scope, series string, year int) (Number, error) {
	stored, err := yearOf(ctx, db, scope, series, year)
	if stored.last.Value == 0 {
		return Number{}, err
	}
	return stored.last, err
}

// Check compares the caller's records of a series and year with the numbers given out and returns ErrMismatch when one is missing or too many.
// It sees only how many records there are and the highest, so the caller's table needs a unique index on tenant, series, year and number.
// It holds the series while count runs, so call it inside a transaction and let count read through the same one.
func Check(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, year int, count func() (Found, error)) error {
	if _, err := hold(ctx, tx, scope, series); err != nil {
		return err
	}
	stored, err := yearOf(ctx, tx, scope, series, year)
	if err != nil {
		return err
	}
	found, err := count()
	if err != nil {
		return fmt.Errorf("numberseries: count %s: %w", series, err)
	}
	want := stored.last.Value - stored.noRecords
	if found.Count != want || found.Highest > stored.last.Value || want > 0 && found.Highest < stored.given {
		return fmt.Errorf("%w: %s of %d stands at %d and needs %d records, found %d with the highest %d", ErrMismatch, series, year, stored.last.Value, want, found.Count, found.Highest)
	}
	return nil
}

func (n Numbers) today() time.Time {
	zone := n.Zone
	if zone == nil {
		zone = time.UTC
	}
	return dayOf(n.Clock.Now().In(zone))
}

func dayOf(moment time.Time) time.Time {
	year, month, day := moment.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
