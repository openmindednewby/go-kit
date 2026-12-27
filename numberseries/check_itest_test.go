package numberseries_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/openmindednewby/go-kit/numberseries"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/tenant"
)

func (r *rig) check(ctx context.Context, who tenant.Scope, year int) error {
	return r.db.Pool().InTx(ctx, func(tx pg.Tx) error {
		return numberseries.Check(ctx, tx, who, tickets, year, func() (found numberseries.Found, err error) {
			err = tx.QueryRow(ctx, "SELECT count(*), COALESCE(max(number), 0) FROM notes WHERE tenant_id = $1 AND series = $2 AND year = $3", who.ID(), tickets, year).
				Scan(&found.Count, &found.Highest)
			return found, err
		})
	})
}

func TestCheck_WithTwoYears_FindsAMissingRecordInEither(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for _, moment := range []string{"2027-03-10T09:00:00Z", "2028-03-10T09:00:00Z"} {
		r.clock.set(t, moment)
		for range 3 {
			r.take(t, scope, tickets)
		}
	}
	whole := []error{r.check(t.Context(), scope, 2027), r.check(t.Context(), scope, 2028), r.check(t.Context(), scope, 2026), r.check(t.Context(), other, 2027)}
	for name, statement := range map[string]string{
		"the last one of a closed year": "DELETE FROM notes WHERE year = 2027 AND number = 3",
		"one in the middle":             "DELETE FROM notes WHERE year = 2027 AND number = 2",
		"every record":                  "DELETE FROM notes WHERE year = 2027",
		"one more than was given out":   "INSERT INTO notes VALUES ('t1', 'tickets', 2027, 4, '2027-12-01')",
		"two more, with a hole before":  "INSERT INTO notes SELECT 't1', 'tickets', 2027, n, '2027-12-01' FROM generate_series(5, 6) n",
	} {
		r.db.Exec(t, "CREATE TABLE kept AS SELECT * FROM notes")
		r.db.Exec(t, statement)

		if err := r.check(t.Context(), scope, 2027); !errors.Is(err, numberseries.ErrMismatch) {
			t.Errorf("%s: %v; want ErrMismatch", name, err)
		}
		if err := r.check(t.Context(), scope, 2028); err != nil {
			t.Errorf("%s: the other year says %v; want nil", name, err)
		}
		r.db.Exec(t, "TRUNCATE notes")
		r.db.Exec(t, "INSERT INTO notes SELECT * FROM kept")
		r.db.Exec(t, "DROP TABLE kept")
	}

	if err := errors.Join(whole...); err != nil {
		t.Fatalf("complete series: %v; want nil", err)
	}
}

func TestCheck_WhileNumbersAreTaken_RaisesNoFalseAlarm(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	taken := make([]error, 40)
	var group sync.WaitGroup
	group.Go(func() {
		for i := range taken {
			_, taken[i] = r.note(context.Background(), r.db.Pool(), scope, tickets, nil)
		}
	})

	for range 20 {
		if err := r.check(t.Context(), scope, 2027); err != nil {
			t.Errorf("check: %v; want nil", err)
		}
	}
	group.Wait()

	if err := errors.Join(taken...); err != nil {
		t.Fatal(err)
	}
}

func TestLast_AfterANewYear_KnowsBothYears(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	r.take(t, scope, tickets)
	r.clock.set(t, "2028-02-01T09:00:00Z")
	r.take(t, scope, tickets)
	want := map[int]numberseries.Number{2026: {}, 2027: number(2027, 2, "2027-03-10"), 2028: number(2028, 1, "2028-02-01")}

	for year, expected := range want {
		got, err := numberseries.Last(t.Context(), r.db.Pool(), scope, tickets, year)

		if err != nil || got != expected {
			t.Errorf("%d: %+v, %v; want %+v", year, got, err, expected)
		}
	}
	if _, err := numberseries.Last(t.Context(), r.db.Pool(), tenant.Scope{}, tickets, 2027); !errors.Is(err, tenant.ErrMissing) {
		t.Errorf("without a tenant: %v; want ErrMissing", err)
	}
}
