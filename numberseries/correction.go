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
// NoRecords says that the numbers it adds were given out elsewhere, so Check expects no records of them.
type Correction struct {
	Last       Number
	NoRecords  bool
	Reason, By string
}

// SetLast is for an operator, after a wrong clock, a restored backup, or to go on with an older series. It keeps who, why, old and new.
// The number never goes below one that was given out in that year; the date may go back. It needs a transaction like Take.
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
	if c.Last.Value < before.last.Value {
		return fmt.Errorf("%w: %d of %d is given out, not %d", ErrBelowGiven, before.last.Value, c.Last.Year, c.Last.Value)
	}
	var added int64
	if c.NoRecords {
		added = c.Last.Value - before.last.Value
	}
	if err := current.store(ctx, tx, scope, series, c.Last, added); err != nil {
		return err
	}
	return keep(ctx, tx, scope, series, before.last, c)
}

func keep(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, old Number, c Correction) error {
	var oldDate *time.Time
	if !old.Date.IsZero() {
		oldDate = &old.Date
	}
	if _, err := tx.Exec(ctx, "INSERT INTO platform.number_series_corrections (tenant_id, series, year, old_number, new_number, old_date, new_date, no_records, reason, changed_by) "+
		"VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)", scope.ID(), series, c.Last.Year, old.Value, c.Last.Value, oldDate, c.Last.Date, c.NoRecords, c.Reason, c.By); err != nil {
		return fmt.Errorf("numberseries: keep the correction of %s: %w", series, err)
	}
	return nil
}
