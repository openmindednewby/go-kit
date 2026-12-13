package ratelimit_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/ratelimit"
)

const clientKey = "ip:203.0.113.7"

var windowStart = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

func newLimiter(t *testing.T, rule ratelimit.Rule, clk clock.Clock) *ratelimit.Memory {
	t.Helper()
	limiter, err := ratelimit.NewMemory(rule, clk)
	if err != nil {
		t.Fatalf("NewMemory: %v", err)
	}
	return limiter
}

func hitAt(t *testing.T, limiter *ratelimit.Memory, clk *clock.Fake, at time.Time, key string) ratelimit.Decision {
	t.Helper()
	clk.Set(at)
	decision, err := limiter.Allow(context.Background(), key)
	if err != nil {
		t.Fatalf("Allow: %v", err)
	}
	return decision
}

func hitEveryTenMinutes(t *testing.T, limiter *ratelimit.Memory, clk *clock.Fake, hits int, key string) {
	t.Helper()
	for i := range hits {
		hitAt(t, limiter, clk, windowStart.Add(time.Duration(i)*10*time.Minute), key)
	}
}

func TestAllow_WithSixthHitInsideWindow_RefusesWithRetryAfter(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: windowStart}
	limiter := newLimiter(t, ratelimit.Rule{Limit: 5, Window: time.Hour}, clk)
	hitEveryTenMinutes(t, limiter, clk, 5, clientKey)

	sixth := hitAt(t, limiter, clk, windowStart.Add(50*time.Minute), clientKey)

	if sixth.Allowed || sixth.RetryAfter != 10*time.Minute {
		t.Fatalf("sixth hit = %+v, want refused with RetryAfter 10m", sixth)
	}
}

func TestAllow_WithOldestHitLeavingWindow_AllowsAgain(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: windowStart}
	limiter := newLimiter(t, ratelimit.Rule{Limit: 5, Window: time.Hour}, clk)
	hitEveryTenMinutes(t, limiter, clk, 5, clientKey)
	hitAt(t, limiter, clk, windowStart.Add(50*time.Minute), clientKey)

	next := hitAt(t, limiter, clk, windowStart.Add(time.Hour), clientKey)

	if !next.Allowed {
		t.Fatalf("hit at window end = %+v, want allowed (refused hits are not counted)", next)
	}
}

func TestAllow_WithOtherKeyAtLimit_CountsKeysSeparately(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: windowStart}
	limiter := newLimiter(t, ratelimit.Rule{Limit: 5, Window: time.Hour}, clk)
	hitEveryTenMinutes(t, limiter, clk, 5, clientKey)

	other := hitAt(t, limiter, clk, windowStart.Add(50*time.Minute), "ip:198.51.100.9")

	if !other.Allowed {
		t.Fatalf("other key = %+v, want allowed", other)
	}
}

func TestAllow_WithSecondAttemptInsideCooldown_RefusesUntilCooldownEnds(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: windowStart}
	limiter := newLimiter(t, ratelimit.Rule{Limit: 1, Window: 10 * time.Minute}, clk)
	hitAt(t, limiter, clk, windowStart, "email:someone@example.com")

	second := hitAt(t, limiter, clk, windowStart.Add(3*time.Minute), "email:someone@example.com")

	if second.Allowed || second.RetryAfter != 7*time.Minute {
		t.Fatalf("second attempt = %+v, want refused with RetryAfter 7m", second)
	}
}

func TestAllow_WithConcurrentHitsOnOneKey_AllowsExactlyTheLimit(t *testing.T) {
	t.Parallel()
	clk := &clock.Fake{At: windowStart}
	limiter := newLimiter(t, ratelimit.Rule{Limit: 5, Window: time.Hour}, clk)
	var allowed atomic.Int64
	var wg sync.WaitGroup

	for range 40 {
		wg.Go(func() {
			if decision, err := limiter.Allow(context.Background(), clientKey); err == nil && decision.Allowed {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()

	if allowed.Load() != 5 {
		t.Fatalf("allowed = %d of 40 concurrent hits, want 5", allowed.Load())
	}
}

func TestNewMemory_WithZeroLimitOrWindow_ReturnsInvalidRule(t *testing.T) {
	t.Parallel()
	rules := []ratelimit.Rule{{Limit: 0, Window: time.Hour}, {Limit: 5, Window: 0}, {Limit: -1, Window: time.Hour}}

	for _, rule := range rules {
		_, err := ratelimit.NewMemory(rule, &clock.Fake{At: windowStart})

		if !errors.Is(err, ratelimit.ErrInvalidRule) {
			t.Fatalf("NewMemory(%+v) err = %v, want ErrInvalidRule", rule, err)
		}
	}
}
