package numberseries

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/tenant"
)

// Correction sets the last number by hand: the next number of that year follows it, from its date on.
// NoRecords is how many numbers of that year have no record here because another system gave them out; it replaces an earlier figure.
type Correction struct {
	Last       Number
	NoRecords  int64
	Reason, By string
}

// SetLast is for an operator, after a wrong clock, a restored backup, or to go on with an older series. It keeps who, why, old and new.
// The number never goes below one that Take gave out in that year; a mistyped one can be set again. It needs a transaction like Take.
func (n Numbers) SetLast(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, c Correction) error {
	c.Last.Date = dayOf(c.Last.Date)
	if strings.TrimSpace(c.Reason) == "" || strings.TrimSpace(c.By) == "" || c.Last.Date.Year() != c.Last.Year || c.Last.Date.After(n.today()) {
		return fmt.Errorf("%w: it needs a reason, a person and a date of %d that is not after today", ErrCorrection, c.Last.Year)
	}
	current, err := hold(ctx, tx, scope, series)
	if err != nil {
		return err
	}
	before, err := yearOf(ctx, tx, scope, series, c.Last.Year)
	if err != nil {
		return err
	}
	if c.Last.Value < before.given {
		return fmt.Errorf("%w: %d of %d is given out, not %d", ErrBelowGiven, before.given, c.Last.Year, c.Last.Value)
	}
	if c.NoRecords < 0 || c.NoRecords > c.Last.Value {
		return fmt.Errorf("%w: %d of %d numbers cannot be without records", ErrCorrection, c.NoRecords, c.Last.Value)
	}
	right, err := lastUntil(ctx, tx, scope, series, n.today(), current.date, before.last.Date, c.Last.Date)
	if err != nil {
		return err
	}
	if err := current.store(ctx, tx, scope, series, right, storedYear{last: c.Last, given: before.given, noRecords: c.NoRecords}); err != nil {
		return err
	}
	return keep(ctx, tx, scope, series, before, c)
}

func lastUntil(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, today time.Time, known ...time.Time) (time.Time, error) {
	var right time.Time
	if err := tx.QueryRow(ctx, "SELECT COALESCE(max(last_date), '0001-01-01') FROM platform.number_series_years WHERE tenant_id = $1 AND series = $2 AND last_date <= $3",
		scope.ID(), series, today).Scan(&right); err != nil {
		return time.Time{}, fmt.Errorf("numberseries: read the dates of %s: %w", series, err)
	}
	for _, day := range known {
		if day.After(right) && !day.After(today) {
			right = day
		}
	}
	return right, nil
}

func keep(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, old storedYear, c Correction) error {
	var oldDate *time.Time
	if !old.last.Date.IsZero() {
		oldDate = &old.last.Date
	}
	if _, err := tx.Exec(ctx, "INSERT INTO platform.number_series_corrections (tenant_id, series, year, old_number, new_number, old_date, new_date, old_no_records, no_records, reason, changed_by) "+
		"VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)", scope.ID(), series, c.Last.Year, old.last.Value, c.Last.Value, oldDate, c.Last.Date, old.noRecords, c.NoRecords, c.Reason, c.By); err != nil {
		return fmt.Errorf("numberseries: keep the correction of %s: %w", series, err)
	}
	return nil
}
