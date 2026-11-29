package stryve

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/cache"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
)

func TestLimiterSharesBudgetsAcrossProcesses(t *testing.T) {
	dsn := os.Getenv("TEST_REDIS_URL")
	if dsn == "" {
		t.Skip("TEST_REDIS_URL required")
	}
	c, err := cache.Open(context.Background(), config.Redis{URL: dsn}, config.Env("stryve-test-"+t.Name()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	keys := []string{c.Key(0, "stryve", "{outbound}", "global"), c.Key(0, "stryve", "{outbound}", "connection:7"), c.Key(0, "stryve", "{outbound}", "pause")}
	t.Cleanup(func() { c.Redis().Del(context.Background(), keys...) })
	c.Redis().Del(context.Background(), keys...)
	first := NewLimiter(LimiterConfig{Cache: c})
	second := NewLimiter(LimiterConfig{Cache: c})
	var accepted atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 90; i++ {
		wg.Go(func() {
			if ok, _ := []*Limiter{first, second}[i%2].Reserve(7, Background); ok {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if got := accepted.Load(); got != 45 {
		t.Fatalf("background calls = %d, want 45", got)
	}
	for i := 0; i < 15; i++ {
		if ok, _ := second.Reserve(7, BuyerInitiated); !ok {
			t.Fatalf("buyer reserve denied at %d", i)
		}
	}
	if ok, _ := first.Reserve(7, BuyerInitiated); ok {
		t.Fatal("processes exceeded shared global budget")
	}
	// A different connection must still obey the global limit.
	if ok, _ := second.Reserve(8, BuyerInitiated); ok {
		t.Fatal("new connection bypassed shared global budget")
	}
	c.Redis().Del(context.Background(), keys...)
	first = NewLimiter(LimiterConfig{Cache: c, GlobalRPM: 600})
	second = NewLimiter(LimiterConfig{Cache: c, GlobalRPM: 600})
	for i := 0; i < 45; i++ {
		if ok, _ := first.Reserve(7, Background); !ok {
			t.Fatalf("per-connection slot %d refused", i)
		}
	}
	if ok, _ := second.Reserve(7, Background); ok {
		t.Fatal("another process bypassed per-connection budget")
	}
	if ok, _ := second.Reserve(8, Background); !ok {
		t.Fatal("another connection inherited the exhausted connection budget")
	}
	defer c.Redis().Del(context.Background(), c.Key(0, "stryve", "{outbound}", "connection:8"))
	c.Redis().Del(context.Background(), keys...)
	first.Observe(0, true, 429, 5*time.Second)
	third := NewLimiter(LimiterConfig{Cache: c})
	if ok, wait := third.Reserve(7, BuyerInitiated); ok || wait <= 0 {
		t.Fatal("new process ignored shared pause")
	}
}

func TestLimiterFallsBackWhenCacheNotConnected(t *testing.T) {
	l := NewLimiter(LimiterConfig{Cache: cache.New(config.EnvDev)})
	for i := 0; i < 45; i++ {
		if ok, _ := l.Reserve(1, Background); !ok {
			t.Fatalf("fallback call %d denied", i)
		}
	}
	if ok, _ := l.Reserve(1, Background); ok {
		t.Fatal("fallback bypassed reserve")
	}
}
