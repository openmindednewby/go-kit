package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/openmindednewby/go-kit/clock"
)

var ErrInvalidJob = errors.New("jobs: invalid job")

type job struct {
	name     string
	interval time.Duration
	run      func(context.Context) error
	next     time.Time
	ran      bool
}

// Runner runs registered jobs when they are due; a failing job is reported by name and retried at its next interval.
type Runner struct {
	clock     clock.Clock
	onFailure func(name string, err error)
	mu        sync.Mutex
	jobs      []*job
}

func NewRunner(clk clock.Clock, onFailure func(name string, err error)) *Runner {
	if clk == nil {
		clk = clock.System{}
	}
	return &Runner{clock: clk, onFailure: onFailure}
}

// Every registers a job that runs on the first RunDue and then once per interval.
func (r *Runner) Every(name string, interval time.Duration, run func(context.Context) error) error {
	if name == "" || interval <= 0 || run == nil {
		return fmt.Errorf("%w: %q needs a name, a positive interval and a function", ErrInvalidJob, name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.jobs {
		if existing.name == name {
			return fmt.Errorf("%w: %q is already registered", ErrInvalidJob, name)
		}
	}
	r.jobs = append(r.jobs, &job{name: name, interval: interval, run: run})
	return nil
}

// RunDue runs, in registration order, every job whose interval has passed since its last run.
func (r *Runner) RunDue(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	for _, due := range r.jobs {
		if due.ran && now.Before(due.next) {
			continue
		}
		due.ran = true
		due.next = now.Add(due.interval)
		if err := due.run(ctx); err != nil && r.onFailure != nil {
			r.onFailure(due.name, fmt.Errorf("jobs: %s: %w", due.name, err))
		}
	}
}
