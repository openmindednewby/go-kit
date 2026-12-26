package numberseries_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/numberseries"
	"github.com/openmindednewby/go-kit/pg"
)

const (
	takers     = 50
	takesEach  = 6
	failsEvery = 10
)

func wide(t *testing.T, r *rig) *pg.Pool {
	t.Helper()
	pool, err := pg.Open(t.Context(), r.db.AppDSN()+"&pool_max_conns=50")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestTake_WithFiftyTakersAndFailures_LeavesNoGap(t *testing.T) {
	r := newRig(t)
	pool := wide(t, r)
	errs := make([]error, takers*takesEach)
	var group sync.WaitGroup

	for taker := range takers {
		group.Go(func() {
			who := scope
			if taker%2 == 1 {
				who = other
			}
			for i := range takesEach {
				var fail error
				if (taker+i)%failsEvery < 2 {
					fail = errCallerFail
				}
				if _, err := r.note(context.Background(), pool, who, tickets, fail); !errors.Is(err, fail) {
					errs[taker*takesEach+i] = err
				}
			}
		})
	}
	group.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	stored := r.db.Count(t, "SELECT count(*) FROM notes")
	broken := r.db.Count(t, "SELECT count(*) FROM (SELECT count(*) AS n, max(number) AS top, min(number) AS low FROM notes GROUP BY tenant_id) s WHERE n <> top OR low <> 1")
	if want := takers * takesEach * (failsEvery - 2) / failsEvery; stored != want || broken != 0 {
		t.Fatalf("%d numbers, %d tenants with a gap; want %d and none", stored, broken, want)
	}
}

func TestTake_WhileAnotherHoldsTheSeriesOverMidnight_DatesTheNumberAfterTheWait(t *testing.T) {
	r := newRig(t)
	r.clock.set(t, "2027-12-31T21:59:00Z")
	pool := wide(t, r)
	var before, after numberseries.Number
	var waited error
	var group sync.WaitGroup

	err := pool.InTx(t.Context(), func(tx pg.Tx) (err error) {
		if before, err = r.numbers.Take(t.Context(), tx, scope, tickets); err != nil {
			return err
		}
		group.Go(func() { after, waited = r.note(context.Background(), pool, scope, tickets, nil) })
		r.untilWaiting(t)
		free, err := r.note(t.Context(), pool, other, tickets, nil)
		if err != nil || free.Value != 1 {
			t.Errorf("another tenant got %+v, %v; want it not to wait", free, err)
		}
		r.clock.set(t, "2027-12-31T22:01:00Z")
		return nil
	})
	group.Wait()

	if err != nil || waited != nil || before != number(2027, 1, "2027-12-31") || after != number(2028, 1, "2028-01-01") {
		t.Fatalf("got %+v (%v) and %+v (%v); want 1 of 2027, then 1 of 2028", before, err, after, waited)
	}
}

func (r *rig) untilWaiting(t *testing.T) {
	t.Helper()
	for range 200 {
		if r.db.Count(t, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("nobody waits for the series; want the second taker to wait")
}
