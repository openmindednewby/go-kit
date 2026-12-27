package numberseries

import (
	"context"
	"fmt"
	"time"

	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/tenant"
)

type held struct {
	date        time.Time
	transaction string
}

type storedYear struct {
	last             Number
	given, noRecords int64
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
	if err := tx.QueryRow(ctx, "INSERT INTO platform.number_series (tenant_id, series) VALUES ($1, $2) "+
		"ON CONFLICT (tenant_id, series) DO UPDATE SET series = excluded.series RETURNING last_date, pg_current_xact_id()::text", scope.ID(), series).
		Scan(&date, &one.transaction); err != nil {
		return held{}, fmt.Errorf("numberseries: hold %s: %w", series, err)
	}
	if date != nil {
		one.date = *date
	}
	return one, nil
}

func yearOf(ctx context.Context, db pg.Tx, scope tenant.Scope, series string, year int) (storedYear, error) {
	if scope.ID() == "" {
		return storedYear{}, tenant.ErrMissing
	}
	rows, err := db.Query(ctx, "SELECT year, last_number, last_date, given, no_records FROM platform.number_series_years WHERE tenant_id = $1 AND series = $2 AND year = $3", scope.ID(), series, year)
	if err != nil {
		return storedYear{}, fmt.Errorf("numberseries: read %s: %w", series, err)
	}
	defer rows.Close()
	var stored storedYear
	for rows.Next() {
		if err := rows.Scan(&stored.last.Year, &stored.last.Value, &stored.last.Date, &stored.given, &stored.noRecords); err != nil {
			return storedYear{}, fmt.Errorf("numberseries: read %s: %w", series, err)
		}
	}
	return stored, rows.Err()
}

func (h held) store(ctx context.Context, tx pg.Tx, scope tenant.Scope, series string, date time.Time, year storedYear) error {
	done, err := tx.Exec(ctx, "UPDATE platform.number_series SET last_date = $3 WHERE tenant_id = $1 AND series = $2 AND pg_current_xact_id()::text = $4",
		scope.ID(), series, date, h.transaction)
	if err != nil {
		return fmt.Errorf("numberseries: store %s: %w", series, err)
	}
	if done.RowsAffected() == 0 {
		return ErrNoTransaction
	}
	if _, err := tx.Exec(ctx, "INSERT INTO platform.number_series_years (tenant_id, series, year, given, last_number, last_date, no_records) VALUES ($1, $2, $3, $4, $5, $6, $7) "+
		"ON CONFLICT (tenant_id, series, year) DO UPDATE SET given = excluded.given, last_number = excluded.last_number, last_date = excluded.last_date, no_records = excluded.no_records",
		scope.ID(), series, year.last.Year, year.given, year.last.Value, year.last.Date, year.noRecords); err != nil {
		return fmt.Errorf("numberseries: store %s: %w", series, err)
	}
	return nil
}
