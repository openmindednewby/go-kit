package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/openmindednewby/go-kit/clock"
)

var ErrInvalidRule = errors.New("ratelimit: invalid rule")

// Rule allows at most Limit hits per key in any sliding Window.
type Rule struct {
	Limit  int
	Window time.Duration
}

// Decision says whether a hit is allowed and, when refused, how long until the next hit would be.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
}

// Limiter is the contract every store (in-memory now, shared later) answers.
type Limiter interface {
	Allow(ctx context.Context, key string) (Decision, error)
}

// Memory is a per-process sliding-window log; refused hits are not counted.
type Memory struct {
	rule      Rule
	clock     clock.Clock
	mu        sync.Mutex
	hits      map[string][]time.Time
	lastSweep time.Time
}

func NewMemory(rule Rule, clk clock.Clock) (*Memory, error) {
	if rule.Limit <= 0 || rule.Window <= 0 {
		return nil, fmt.Errorf("%w: limit %d and window %s must be positive", ErrInvalidRule, rule.Limit, rule.Window)
	}
	if clk == nil {
		clk = clock.System{}
	}
	return &Memory{rule: rule, clock: clk, hits: map[string][]time.Time{}, lastSweep: clk.Now()}, nil
}

func (m *Memory) Allow(_ context.Context, key string) (Decision, error) {
	now := m.clock.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	inWindow := m.inWindow(m.hits[key], now)
	if len(inWindow) >= m.rule.Limit {
		m.hits[key] = inWindow
		return Decision{RetryAfter: inWindow[0].Add(m.rule.Window).Sub(now)}, nil
	}
	m.hits[key] = append(inWindow, now)
	return Decision{Allowed: true}, nil
}

func (m *Memory) inWindow(hits []time.Time, now time.Time) []time.Time {
	start := 0
	for start < len(hits) && !now.Before(hits[start].Add(m.rule.Window)) {
		start++
	}
	return hits[start:]
}

func (m *Memory) sweep(now time.Time) {
	if now.Sub(m.lastSweep) < m.rule.Window {
		return
	}
	m.lastSweep = now
	for key, hits := range m.hits {
		if len(m.inWindow(hits, now)) == 0 {
			delete(m.hits, key)
		}
	}
}
