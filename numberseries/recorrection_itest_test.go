package numberseries_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/openmindednewby/go-kit/numberseries"
	"github.com/openmindednewby/go-kit/pg"
)

func older(value, noRecords int64) numberseries.Correction {
	c := corrected(number(2027, value, "2027-03-10"))
	c.NoRecords = noRecords
	return c
}

func TestSetLast_AfterAMistypedNumber_ReplacesItAndItsShare(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	r.take(t, scope, tickets)
	mistyped := r.set(t, older(5000, 4998))

	err := r.set(t, older(500, 498))
	below := r.set(t, older(1, 0))
	next := r.take(t, scope, tickets)

	if mistyped != nil || err != nil || !errors.Is(below, numberseries.ErrBelowGiven) || next.Value != 501 {
		t.Fatalf("set %v, again %v, below 2 %v, next %d; want nil, nil, ErrBelowGiven, 501", mistyped, err, below, next.Value)
	}
	if err := r.check(t.Context(), scope, 2027); err != nil {
		t.Errorf("check: %v; want 3 records to be complete", err)
	}
	if err := r.set(t, older(500, 498)); !errors.Is(err, numberseries.ErrBelowGiven) {
		t.Errorf("500 after 501 was given out: %v; want ErrBelowGiven", err)
	}
}

func TestSetLast_WhenTheShareWasForgotten_AddsItBeforeAndAfterATake(t *testing.T) {
	t.Parallel()
	for name, takes := range map[string]int64{"before": 0, "after": 2} {
		r := newRig(t)
		forgotten := r.set(t, older(500, 0))
		for range takes {
			r.take(t, scope, tickets)
		}
		alert := r.check(t.Context(), scope, 2027)

		err := r.set(t, older(500+takes, 500))

		if forgotten != nil || !errors.Is(alert, numberseries.ErrMismatch) || err != nil || r.check(t.Context(), scope, 2027) != nil {
			t.Errorf("%s: set %v, check %v, again %v, check %v; want nil, ErrMismatch, nil, nil", name, forgotten, alert, err, r.check(t.Context(), scope, 2027))
		}
	}
}

func TestSetLast_OfAnEarlierYear_LeavesTheSeriesOnItsDate(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	r.clock.set(t, "2027-03-20T09:00:00Z")

	err := r.set(t, corrected(number(2026, 9, "2026-12-31")))
	r.clock.set(t, "2026-12-31T09:00:00Z")
	_, back := r.note(t.Context(), r.db.Pool(), scope, tickets, nil)
	r.clock.set(t, "2030-05-05T09:00:00Z")
	r.take(t, scope, tickets)
	r.clock.set(t, "2027-03-20T09:00:00Z")
	again := r.set(t, corrected(number(2026, 10, "2026-12-31")))
	next := r.take(t, scope, tickets)

	day := r.db.Count(t, "SELECT count(*) FROM platform.number_series WHERE last_date = '2027-03-20'")
	if err != nil || !errors.Is(back, numberseries.ErrClockBack) || again != nil || next != number(2027, 2, "2027-03-20") || day != 1 {
		t.Fatalf("set %v, a take in 2026 %v, set again %v, next %+v; want nil, ErrClockBack, nil, 2 of 2027", err, back, again, next)
	}
}

func TestSetLast_OfAnEarlierYearAfterAWrongClock_GoesBackToTheLastRightDate(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	r.clock.set(t, "2030-05-05T09:00:00Z")
	r.take(t, scope, tickets)
	r.clock.set(t, "2027-03-20T09:00:00Z")
	if err := r.set(t, corrected(number(2026, 9, "2026-12-31"))); err != nil {
		t.Fatal(err)
	}
	r.clock.set(t, "2026-12-31T09:00:00Z")

	_, err := r.note(t.Context(), r.db.Pool(), scope, tickets, nil)

	if !errors.Is(err, numberseries.ErrClockBack) {
		t.Fatalf("a take in 2026 after 2027: %v; want ErrClockBack", err)
	}
}

func TestSetLast_WhileANumberIsTaken_WaitsAndSeesIt(t *testing.T) {
	r := newRig(t)
	var late error
	var group sync.WaitGroup

	err := r.db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		if _, err := r.numbers.Take(t.Context(), tx, scope, tickets); err != nil {
			return err
		}
		group.Go(func() { late = r.setLater(older(0, 0)) })
		r.untilWaiting(t)
		return nil
	})
	group.Wait()

	if err != nil || !errors.Is(late, numberseries.ErrBelowGiven) {
		t.Fatalf("take %v, then set to 0 %v; want nil and ErrBelowGiven", err, late)
	}
}

func TestSetLast_WhileAnotherIsMade_WaitsAndReplacesIt(t *testing.T) {
	r := newRig(t)
	var late, taken error
	var next numberseries.Number
	var group sync.WaitGroup

	err := r.db.Pool().InTx(t.Context(), func(tx pg.Tx) error {
		if err := r.numbers.SetLast(t.Context(), tx, scope, tickets, older(5000, 5000)); err != nil {
			return err
		}
		group.Go(func() { late = r.setLater(older(500, 500)) })
		r.untilWaiting(t)
		return nil
	})
	group.Wait()
	next, taken = r.note(t.Context(), r.db.Pool(), scope, tickets, nil)

	seen := r.db.Count(t, "SELECT count(*) FROM platform.number_series_corrections WHERE old_number = 5000 AND new_number = 500 AND old_no_records = 5000 AND no_records = 500")
	if err != nil || late != nil || taken != nil || next.Value != 501 || seen != 1 {
		t.Fatalf("set %v, second %v, take %v %d, %d corrections from 5000 to 500; want 501 and 1", err, late, taken, next.Value, seen)
	}
}

func (r *rig) setLater(c numberseries.Correction) error {
	return r.db.Pool().InTx(context.Background(), func(tx pg.Tx) error { return r.numbers.SetLast(context.Background(), tx, scope, tickets, c) })
}

func TestCheck_WithAWrongNumberOnTheOnlyRecord_FindsIt(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if err := r.set(t, older(500, 500)); err != nil {
		t.Fatal(err)
	}
	r.take(t, scope, tickets)
	r.db.Exec(t, "UPDATE notes SET number = 500")

	err := r.check(t.Context(), scope, 2027)

	if !errors.Is(err, numberseries.ErrMismatch) {
		t.Fatalf("record 500 in place of 501: %v; want ErrMismatch", err)
	}
}
