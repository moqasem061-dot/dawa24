package ui

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"sync"
	"time"
)

type signalRateLimit struct {
	mu     sync.Mutex
	counts map[string]int
	until  time.Time
	redis  *httpx.Limiter
}

func newSignalRateLimit(redis *httpx.Limiter) *signalRateLimit {
	return &signalRateLimit{counts: map[string]int{}, redis: redis}
}
func (l *signalRateLimit) allow(ctx context.Context, key string, max int) bool {
	l.mu.Lock()
	now := time.Now()
	if !now.Before(l.until) {
		l.counts = map[string]int{}
		l.until = now.Add(time.Minute)
	}
	count, exists := l.counts[key]
	if !exists && len(l.counts) >= 10000 {
		l.mu.Unlock()
		return false
	}
	if count >= max {
		l.mu.Unlock()
		return false
	}
	l.counts[key] = count + 1
	l.mu.Unlock()
	if l.redis != nil {
		allowed, _, _, err := l.redis.AllowKey(ctx, "stryve:signal:"+key, max, time.Minute)
		if err == nil {
			return allowed
		}
	}
	return true
}
