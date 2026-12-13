package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/jobs"
)

var firstTick = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

var errDrift = errors.New("balance differs from the sum of entries")

type failure struct {
	name string
	err  error
}

type counter struct{ runs int }

func (c *counter) run(context.Context) error {
	c.runs++
	return nil
}

func hourlyRunner(t *testing.T, clk clock.Clock, job func(context.Context) error, failures *[]failure) *jobs.Runner {
	t.Helper()
	runner := jobs.NewRunner(clk, func(name string, err error) { *failures = append(*failures, failure{name, err}) })
	if err := runner.Every("ledger-invariant", time.Hour, job); err != nil {
		t.Fatalf("Every: %v", err)
	}
	return runner
}

func runDueAt(runner *jobs.Runner, clk *clock.Fake, at time.Time) {
	clk.Set(at)
	runner.RunDue(context.Background())
}

func TestRunDue_WithFirstCall_RunsJobOnce(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: firstTick}
	job := &counter{}
	runner := hourlyRunner(t, clk, job.run, &[]failure{})

	runner.RunDue(context.Background())

	if job.runs != 1 {
		t.Fatalf("runs = %d, want 1", job.runs)
	}
}

func TestRunDue_WithinInterval_DoesNotRunAgain(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: firstTick}
	job := &counter{}
	runner := hourlyRunner(t, clk, job.run, &[]failure{})
	runDueAt(runner, clk, firstTick)

	runDueAt(runner, clk, firstTick.Add(59*time.Minute))

	if job.runs != 1 {
		t.Fatalf("runs = %d after 59 minutes, want 1", job.runs)
	}
}

func TestRunDue_AfterInterval_RunsAgain(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: firstTick}
	job := &counter{}
	runner := hourlyRunner(t, clk, job.run, &[]failure{})
	runDueAt(runner, clk, firstTick)

	runDueAt(runner, clk, firstTick.Add(time.Hour))

	if job.runs != 2 {
		t.Fatalf("runs = %d after one hour, want 2", job.runs)
	}
}

func TestRunDue_WithFailingJob_ReportsFailureWithJobName(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: firstTick}
	failures := []failure{}
	runner := hourlyRunner(t, clk, func(context.Context) error { return errDrift }, &failures)

	runner.RunDue(context.Background())

	if len(failures) != 1 || failures[0].name != "ledger-invariant" || !errors.Is(failures[0].err, errDrift) {
		t.Fatalf("failures = %+v, want one ledger-invariant failure wrapping errDrift", failures)
	}
}

func TestEvery_WithDuplicateNameOrZeroInterval_ReturnsInvalidJob(t *testing.T) {
	t.Parallel()
	runner := jobs.NewRunner(&clock.Fake{At: firstTick}, func(string, error) {})
	if err := runner.Every("ledger-invariant", time.Hour, (&counter{}).run); err != nil {
		t.Fatalf("first Every: %v", err)
	}

	duplicate := runner.Every("ledger-invariant", time.Hour, (&counter{}).run)
	zero := runner.Every("other", 0, (&counter{}).run)

	if !errors.Is(duplicate, jobs.ErrInvalidJob) || !errors.Is(zero, jobs.ErrInvalidJob) {
		t.Fatalf("Every duplicate = %v, zero interval = %v, want ErrInvalidJob for both", duplicate, zero)
	}
}
