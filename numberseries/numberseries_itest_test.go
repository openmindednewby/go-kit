package numberseries_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/numberseries"
	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/pgtest"
	"github.com/openmindednewby/go-kit/tenant"
)

const (
	tickets  = "tickets"
	vouchers = "vouchers"
)

var (
	scope         = tenant.NewScope("t1")
	other         = tenant.NewScope("t2")
	errCallerFail = errors.New("caller failed")
	ahead         = time.FixedZone("two hours ahead", 2*60*60)
)

type movingClock struct{ at atomic.Pointer[time.Time] }

func (c *movingClock) Now() time.Time { return *c.at.Load() }

func (c *movingClock) set(t *testing.T, moment string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, moment)
	if err != nil {
		t.Fatal(err)
	}
	c.at.Store(&at)
}

type rig struct {
	db      *pgtest.DB
	clock   *movingClock
	numbers numberseries.Numbers
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := pgtest.New(t, numberseries.Migrations())
	db.Exec(t, "CREATE TABLE notes (tenant_id text, series text, year int, number bigint, day date, UNIQUE (tenant_id, series, year, number))")
	db.Exec(t, "GRANT SELECT, INSERT ON notes TO "+db.AppRole())
	clock := &movingClock{}
	clock.set(t, "2027-03-10T09:00:00Z")
	return &rig{db: db, clock: clock, numbers: numberseries.Numbers{Clock: clock, Zone: ahead}}
}

func (r *rig) note(ctx context.Context, pool *pg.Pool, who tenant.Scope, series string, fail error) (numberseries.Number, error) {
	var got numberseries.Number
	err := pool.InTx(ctx, func(tx pg.Tx) (err error) {
		if got, err = r.numbers.Take(ctx, tx, who, series); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO notes VALUES ($1, $2, $3, $4, $5)", who.ID(), series, got.Year, got.Value, got.Date); err != nil {
			return err
		}
		return fail
	})
	return got, err
}

func (r *rig) take(t *testing.T, who tenant.Scope, series string) numberseries.Number {
	t.Helper()
	got, err := r.note(t.Context(), r.db.Pool(), who, series, nil)
	if err != nil {
		t.Fatalf("take %s: %v", series, err)
	}
	return got
}

func number(year int, value int64, day string) numberseries.Number {
	date, _ := time.Parse(time.DateOnly, day)
	return numberseries.Number{Year: year, Value: value, Date: date}
}

func TestTake_WithTwoSeriesAndTenants_CountsEachFromOne(t *testing.T) {
	t.Parallel()
	r := newRig(t)

	first, second := r.take(t, scope, tickets), r.take(t, scope, tickets)
	otherSeries, otherTenant := r.take(t, scope, vouchers), r.take(t, other, tickets)

	one, two := number(2027, 1, "2027-03-10"), number(2027, 2, "2027-03-10")
	if first != one || second != two || otherSeries != one || otherTenant != one {
		t.Fatalf("got %+v, %+v, other series %+v, other tenant %+v; want 1, 2, 1, 1 of 10 March 2027", first, second, otherSeries, otherTenant)
	}
}

func TestTake_WhenTheCallerRollsBack_GivesTheNumberAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)

	lost, err := r.note(t.Context(), r.db.Pool(), scope, tickets, errCallerFail)
	next := r.take(t, scope, tickets)

	if !errors.Is(err, errCallerFail) || lost.Value != 2 || next.Value != 2 {
		t.Fatalf("rolled back %d (%v), then %d; want 2 twice", lost.Value, err, next.Value)
	}
}

func TestTake_WhenTheFirstEverRollsBack_StartsAtOne(t *testing.T) {
	t.Parallel()
	r := newRig(t)

	_, err := r.note(t.Context(), r.db.Pool(), scope, tickets, errCallerFail)
	next := r.take(t, scope, tickets)

	if !errors.Is(err, errCallerFail) || next.Value != 1 {
		t.Fatalf("after %v the next is %d; want 1", err, next.Value)
	}
}

func TestTake_WhenTheConnectionDiesBeforeTheCommit_GivesTheNumberAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	var lost numberseries.Number

	err := r.db.Pool().InTx(t.Context(), func(tx pg.Tx) (err error) {
		if lost, err = r.numbers.Take(t.Context(), tx, scope, tickets); err != nil {
			return err
		}
		var pid int
		if err := tx.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		r.db.Exec(t, "SELECT pg_terminate_backend($1)", pid)
		return nil
	})
	next := r.take(t, scope, tickets)

	if err == nil || lost.Value != 2 || next.Value != 2 {
		t.Fatalf("killed with %d (%v), then %d; want an error and 2 twice", lost.Value, err, next.Value)
	}
}

func TestTake_WithoutATransaction_RefusesAndLosesNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)

	_, err := r.numbers.Take(t.Context(), r.db.Pool(), scope, tickets)
	next := r.take(t, scope, tickets)

	if !errors.Is(err, numberseries.ErrNoTransaction) || next.Value != 2 {
		t.Fatalf("on the pool: %v, then %d; want ErrNoTransaction and 2", err, next.Value)
	}
}

func TestTake_InANewYearOfTheZone_StartsAtOneAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.clock.set(t, "2027-12-31T21:59:59Z")
	r.take(t, scope, tickets)
	last := r.take(t, scope, tickets)

	r.clock.set(t, "2027-12-31T22:00:00Z")
	first := r.take(t, scope, tickets)
	r.clock.set(t, "2029-01-02T08:00:00Z")
	yearsLater := r.take(t, scope, tickets)

	if last != number(2027, 2, "2027-12-31") || first != number(2028, 1, "2028-01-01") || yearsLater != number(2029, 1, "2029-01-02") {
		t.Fatalf("got %+v, %+v, %+v; want 2 of 2027, 1 of 2028, 1 of 2029", last, first, yearsLater)
	}
}

func TestTake_WhenTheClockWentBack_RefusesUntilItCaughtUp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.clock.set(t, "2028-01-01T08:00:00Z")
	r.take(t, scope, tickets)

	r.clock.set(t, "2027-12-31T08:00:00Z")
	_, err := r.note(t.Context(), r.db.Pool(), scope, tickets, nil)
	r.clock.set(t, "2028-01-01T07:00:00Z")
	sameDay := r.take(t, scope, tickets)

	if !errors.Is(err, numberseries.ErrClockBack) || sameDay != number(2028, 2, "2028-01-01") {
		t.Fatalf("a day back: %v, an hour back: %+v; want ErrClockBack, then 2 of 2028", err, sameDay)
	}
}

func TestTake_WithoutTenantOrName_Refuses(t *testing.T) {
	t.Parallel()
	r := newRig(t)

	_, noTenant := r.note(t.Context(), r.db.Pool(), tenant.Scope{}, tickets, nil)
	_, noName := r.note(t.Context(), r.db.Pool(), scope, "", nil)

	if !errors.Is(noTenant, tenant.ErrMissing) || !errors.Is(noName, numberseries.ErrNoName) {
		t.Fatalf("without tenant %v, without name %v; want ErrMissing and ErrNoName", noTenant, noName)
	}
}
