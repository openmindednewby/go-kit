package numberseries_test

import (
	"errors"
	"testing"

	"github.com/openmindednewby/go-kit/numberseries"
	"github.com/openmindednewby/go-kit/pg"
)

func (r *rig) set(t *testing.T, c numberseries.Correction) error {
	t.Helper()
	return r.db.Pool().InTx(t.Context(), func(tx pg.Tx) error { return r.numbers.SetLast(t.Context(), tx, scope, tickets, c) })
}

func corrected(last numberseries.Number) numberseries.Correction {
	return numberseries.Correction{Last: last, Reason: "clock was wrong", By: "ann"}
}

func TestSetLast_AfterANumberFromAWrongYear_GoesOnTodayAndKeepsThatNumber(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	r.clock.set(t, "2030-05-05T09:00:00Z")
	r.take(t, scope, tickets)
	r.clock.set(t, "2027-03-11T09:00:00Z")
	_, blocked := r.note(t.Context(), r.db.Pool(), scope, tickets, nil)

	err := r.set(t, corrected(number(2027, 1, "2027-03-10")))
	today := r.take(t, scope, tickets)
	r.clock.set(t, "2030-06-01T09:00:00Z")
	later := r.take(t, scope, tickets)

	if !errors.Is(blocked, numberseries.ErrClockBack) || err != nil || today != number(2027, 2, "2027-03-11") || later != number(2030, 2, "2030-06-01") {
		t.Fatalf("blocked %v, set %v, then %+v and %+v; want ErrClockBack, nil, 2 of 2027 and 2 of 2030", blocked, err, today, later)
	}
	if err := errors.Join(r.check(t.Context(), scope, 2027), r.check(t.Context(), scope, 2030)); err != nil {
		t.Errorf("check: %v; want both years complete", err)
	}
}

func TestSetLast_WhenTheFirstNumberEverHadAWrongDate_StartsTheRightYearAtOne(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.clock.set(t, "2027-11-05T09:00:00Z")
	r.take(t, scope, tickets)
	r.clock.set(t, "2026-03-11T09:00:00Z")

	err := r.set(t, corrected(number(2026, 0, "2026-03-11")))
	first := r.take(t, scope, tickets)

	if err != nil || first != number(2026, 1, "2026-03-11") {
		t.Fatalf("set %v, then %+v; want 1 of 2026", err, first)
	}
}

func TestSetLast_AfterARestoredBackup_AlertsUntilTheRecordsAreEntered(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)

	err := r.set(t, corrected(number(2027, 3, "2027-03-10")))
	missing := r.check(t.Context(), scope, 2027)
	r.db.Exec(t, "INSERT INTO notes SELECT 't1', 'tickets', 2027, n, '2027-03-10' FROM generate_series(2, 3) n")
	next := r.take(t, scope, tickets)

	if err != nil || !errors.Is(missing, numberseries.ErrMismatch) || next.Value != 4 || r.check(t.Context(), scope, 2027) != nil {
		t.Fatalf("set %v, check %v, next %d, check after entering %v; want nil, ErrMismatch, 4, nil", err, missing, next.Value, r.check(t.Context(), scope, 2027))
	}
}

func TestSetLast_WithNumbersGivenOutElsewhere_ExpectsNoRecordsOfThem(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	older := corrected(number(2027, 500, "2027-03-01"))
	older.NoRecords = 500

	err := r.set(t, older)
	before := r.check(t.Context(), scope, 2027)
	next := r.take(t, scope, tickets)
	after := r.check(t.Context(), scope, 2027)
	r.db.Exec(t, "DELETE FROM notes")
	lost := r.check(t.Context(), scope, 2027)

	if err != nil || before != nil || next.Value != 501 || after != nil || !errors.Is(lost, numberseries.ErrMismatch) {
		t.Fatalf("set %v, check %v, next %d, check %v, after losing it %v; want nil, nil, 501, nil, ErrMismatch", err, before, next.Value, after, lost)
	}
}

func TestSetLast_WithAnythingUnsafe_RefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)
	r.take(t, scope, tickets)
	good := number(2027, 5, "2027-03-10")
	for name, tc := range map[string]struct {
		c    numberseries.Correction
		want error
	}{
		"below a given number": {corrected(number(2027, 1, "2027-03-10")), numberseries.ErrBelowGiven},
		"negative":             {corrected(number(2026, -1, "2026-03-10")), numberseries.ErrBelowGiven},
		"no reason":            {numberseries.Correction{Last: good, Reason: " ", By: "ann"}, numberseries.ErrCorrection},
		"nobody":               {numberseries.Correction{Last: good, Reason: "clock"}, numberseries.ErrCorrection},
		"more without records": {numberseries.Correction{Last: good, NoRecords: 6, Reason: "older", By: "ann"}, numberseries.ErrCorrection},
		"date of another year": {corrected(number(2027, 5, "2026-12-31")), numberseries.ErrCorrection},
		"date after today":     {corrected(number(2027, 5, "2027-03-11")), numberseries.ErrCorrection},
	} {
		if err := r.set(t, tc.c); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v; want %v", name, err, tc.want)
		}
	}
	if err := r.numbers.SetLast(t.Context(), r.db.Pool(), scope, tickets, corrected(good)); !errors.Is(err, numberseries.ErrNoTransaction) {
		t.Errorf("on the pool: %v; want ErrNoTransaction", err)
	}

	if next := r.take(t, scope, tickets); next.Value != 3 || r.db.Count(t, "SELECT count(*) FROM platform.number_series_corrections") != 0 {
		t.Fatalf("next %d; want 3 and no correction kept", next.Value)
	}
}

func TestSetLast_WhenDone_KeepsWhoWhyOldAndNewForGood(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.take(t, scope, tickets)

	if err := r.set(t, corrected(number(2027, 7, "2027-03-09"))); err != nil {
		t.Fatal(err)
	}

	const kept = `SELECT count(*) FROM platform.number_series_corrections WHERE tenant_id = 't1' AND series = 'tickets' AND year = 2027 AND old_number = 1 AND new_number = 7
		AND old_date = '2027-03-10' AND new_date = '2027-03-09' AND reason = 'clock was wrong' AND changed_by = 'ann' AND old_no_records = 0 AND no_records = 0`
	for _, statement := range []string{"UPDATE platform.number_series_corrections SET reason = 'x'", "DELETE FROM platform.number_series_corrections", "TRUNCATE platform.number_series_corrections"} {
		if err := r.db.ExecAsApp(t.Context(), statement); err == nil {
			t.Errorf("%s succeeded; want it refused", statement)
		}
	}
	if n := r.db.Count(t, kept); n != 1 {
		t.Fatalf("%d matching corrections; want 1", n)
	}
}

func TestSetLast_WhenAWrongYearArrives_RefusesDatesBeforeItsLastNumber(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.clock.set(t, "2030-05-05T09:00:00Z")
	r.take(t, scope, tickets)
	r.clock.set(t, "2027-03-10T09:00:00Z")
	if err := r.set(t, corrected(number(2027, 0, "2027-03-10"))); err != nil {
		t.Fatal(err)
	}
	r.clock.set(t, "2030-04-01T09:00:00Z")

	_, err := r.note(t.Context(), r.db.Pool(), scope, tickets, nil)

	if !errors.Is(err, numberseries.ErrClockBack) {
		t.Fatalf("a date before number 1 of 2030: %v; want ErrClockBack", err)
	}
}
