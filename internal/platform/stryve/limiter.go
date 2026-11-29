package stryve

import (
	"context"
	"sync"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/cache"
)

// LimiterConfig sizes the two request budgets of research R4. Stryve allows 60
// requests a minute per supplier account, but its limit may be counted per
// server address, so every supplier shares one global budget as well.
type LimiterConfig struct {
	// Cache shares budgets and upstream pauses between server and worker.
	Cache *cache.Cache
	// GlobalRPM is the budget across all connections per minute (default 60).
	GlobalRPM int
	// GlobalBuyerReserve of GlobalRPM is kept for buyer-initiated calls (default 15).
	GlobalBuyerReserve int
	// ConnRPM is the budget of one connection per minute (default 60).
	ConnRPM int
	// ConnBuyerReserve of ConnRPM is kept for buyer-initiated calls (default 15).
	ConnBuyerReserve int
	// PauseThreshold: when Stryve reports this many requests or fewer remaining,
	// all calls pause until the next minute (default 5).
	PauseThreshold int
	// Now is the clock; tests inject one.
	Now func() time.Time
}

func (c LimiterConfig) withDefaults() LimiterConfig {
	if c.GlobalRPM <= 0 {
		c.GlobalRPM = 60
	}
	if c.GlobalBuyerReserve <= 0 || c.GlobalBuyerReserve >= c.GlobalRPM {
		c.GlobalBuyerReserve = min(15, max(1, c.GlobalRPM/4))
	}
	if c.ConnRPM <= 0 {
		c.ConnRPM = 60
	}
	if c.ConnBuyerReserve <= 0 || c.ConnBuyerReserve >= c.ConnRPM {
		c.ConnBuyerReserve = min(15, max(1, c.ConnRPM/4))
	}
	if c.PauseThreshold <= 0 {
		c.PauseThreshold = 5
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

// Limiter decides whether a call may go to Stryve now. Background calls may
// not touch the buyer reserve, so a burst of jobs cannot make a buyer wait.
type Limiter struct {
	cfg LimiterConfig

	mu          sync.Mutex
	global      []time.Time
	conns       map[int64][]time.Time
	pausedUntil time.Time
}

// NewLimiter builds a limiter; zero config values take their defaults.
func NewLimiter(cfg LimiterConfig) *Limiter {
	return &Limiter{cfg: cfg.withDefaults(), conns: make(map[int64][]time.Time)}
}

// Reserve takes one slot for a call by conn at the given priority. When it
// returns false, wait says when to try again. A zero conn skips the
// per-connection budget.
func (l *Limiter) Reserve(conn int64, p Priority) (ok bool, wait time.Duration) {
	return l.reserveContext(context.Background(), conn, p)
}

func (l *Limiter) reserveContext(ctx context.Context, conn int64, p Priority) (bool, time.Duration) {
	if l.cfg.Cache != nil {
		ok, wait, err := l.reserveShared(ctx, conn, p)
		if err == nil && !ok {
			return false, wait
		}
	}
	// Keep a local shadow of admitted calls so Redis outages retain a bounded budget.
	return l.reserveLocal(conn, p)
}

func (l *Limiter) reserveLocal(conn int64, p Priority) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.cfg.Now()
	if now.Before(l.pausedUntil) {
		return false, l.pausedUntil.Sub(now)
	}
	cut := now.Add(-time.Minute)
	l.global = prune(l.global, cut)
	globalLimit, connLimit := l.cfg.GlobalRPM, l.cfg.ConnRPM
	if p != BuyerInitiated {
		globalLimit -= l.cfg.GlobalBuyerReserve
		connLimit -= l.cfg.ConnBuyerReserve
	}
	if globalLimit <= 0 || (conn != 0 && connLimit <= 0) {
		return false, time.Minute
	}
	if len(l.global) >= globalLimit {
		return false, l.global[len(l.global)-globalLimit].Add(time.Minute).Sub(now)
	}
	if conn != 0 {
		c := prune(l.conns[conn], cut)
		l.conns[conn] = c
		if len(c) >= connLimit {
			return false, c[len(c)-connLimit].Add(time.Minute).Sub(now)
		}
		l.conns[conn] = append(c, now)
	}
	l.global = append(l.global, now)
	return true, 0
}

// Observe feeds Stryve's own accounting back in. remaining is the value of
// X-RateLimit-Remaining (haveRemaining false when the header was absent or not
// a number); status is the HTTP status; retryAfter the Retry-After header.
func (l *Limiter) Observe(remaining int, haveRemaining bool, status int, retryAfter time.Duration) {
	l.observeContext(context.Background(), remaining, haveRemaining, status, retryAfter)
}

func (l *Limiter) observeContext(ctx context.Context, remaining int, haveRemaining bool, status int, retryAfter time.Duration) {
	l.mu.Lock()
	now := l.cfg.Now()
	var until time.Time
	switch {
	case status == 429:
		until = nextMinute(now)
		if retryAfter > 0 {
			until = now.Add(retryAfter)
		}
	case haveRemaining && remaining <= l.cfg.PauseThreshold:
		until = nextMinute(now)
	default:
		l.mu.Unlock()
		return
	}
	if until.After(l.pausedUntil) {
		l.pausedUntil = until
	}
	l.mu.Unlock()
	if l.cfg.Cache != nil {
		l.pauseShared(ctx, until.Sub(now))
	}
}

func nextMinute(t time.Time) time.Time { return t.Truncate(time.Minute).Add(time.Minute) }

func prune(s []time.Time, cut time.Time) []time.Time {
	i := 0
	for i < len(s) && !s[i].After(cut) {
		i++
	}
	if i == 0 {
		return s
	}
	return append(s[:0], s[i:]...)
}
