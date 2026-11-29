package stryve

import (
	"sync"
	"time"
)

// breaker is a per-connection circuit breaker with the same behaviour as
// internal/platform/gateway/breaker.go: it opens after threshold failures
// inside window and refuses calls for openFor, so a Stryve outage turns every
// job into an immediate "unavailable" instead of a ten second wait.
type breaker struct {
	mu           sync.Mutex
	failures     int
	threshold    int
	openUntil    time.Time
	openFor      time.Duration
	window       time.Duration
	firstFailure time.Time
	now          func() time.Time
}

func newBreaker(threshold int, window, openFor time.Duration, now func() time.Time) *breaker {
	if now == nil {
		now = time.Now
	}
	return &breaker{threshold: threshold, window: window, openFor: openFor, now: now}
}

func (b *breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.now().Before(b.openUntil)
}

func (b *breaker) success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = 0
	b.firstFailure = time.Time{}
}

func (b *breaker) failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if b.firstFailure.IsZero() || now.Sub(b.firstFailure) > b.window {
		b.firstFailure = now
		b.failures = 0
	}
	b.failures++
	if b.failures >= b.threshold {
		b.openUntil = now.Add(b.openFor)
		b.failures = 0
		b.firstFailure = time.Time{}
	}
}

// breakers hands out one breaker per connection id.
type breakers struct {
	mu        sync.Mutex
	m         map[int64]*breaker
	threshold int
	window    time.Duration
	openFor   time.Duration
	now       func() time.Time
}

func newBreakers(threshold int, window, openFor time.Duration, now func() time.Time) *breakers {
	return &breakers{m: make(map[int64]*breaker), threshold: threshold, window: window, openFor: openFor, now: now}
}

func (bs *breakers) get(conn int64) *breaker {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	b, ok := bs.m[conn]
	if !ok {
		b = newBreaker(bs.threshold, bs.window, bs.openFor, bs.now)
		bs.m[conn] = b
	}
	return b
}
