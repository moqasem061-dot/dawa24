package stryve

import (
	"fmt"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func TestLimiterDefaultReservesFifteenBuyerCalls(t *testing.T) {
	for _, sameConnection := range []bool{false, true} {
		t.Run(fmt.Sprint(sameConnection), func(t *testing.T) {
			l := NewLimiter(LimiterConfig{})
			for i := 0; i < 45; i++ {
				conn := int64(i + 1)
				if sameConnection {
					conn = 1
				}
				if ok, _ := l.Reserve(conn, Background); !ok {
					t.Fatalf("background call %d refused", i+1)
				}
			}
			if ok, _ := l.Reserve(1, Background); ok {
				t.Fatal("background consumed buyer reserve")
			}
			for i := 0; i < 15; i++ {
				if ok, _ := l.Reserve(1, BuyerInitiated); !ok {
					t.Fatalf("reserved buyer call %d refused", i+1)
				}
			}
			if ok, _ := l.Reserve(1, BuyerInitiated); ok {
				t.Fatal("61st call allowed")
			}
		})
	}
}

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(clock *fakeClock) *Limiter {
	return NewLimiter(LimiterConfig{
		GlobalRPM: 50, GlobalBuyerReserve: 10, ConnRPM: 50, ConnBuyerReserve: 10, Now: clock.now,
	})
}

func TestLimiterBackgroundCannotUseBuyerReserve(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 5, 0, time.UTC)}
	l := newTestLimiter(clock)
	// Two connections so the per-connection budget is not the limit.
	for i := 0; i < 40; i++ {
		if ok, _ := l.Reserve(int64(1+i%2), Background); !ok {
			t.Fatalf("background call %d refused before the reserve", i)
		}
	}
	if ok, wait := l.Reserve(1, Background); ok || wait <= 0 || wait > time.Minute {
		t.Fatalf("41st background call: ok=%v wait=%v, want refused with a wait", ok, wait)
	}
	// The 10 reserved slots are still there for buyers.
	for i := 0; i < 10; i++ {
		if ok, _ := l.Reserve(3, BuyerInitiated); !ok {
			t.Fatalf("buyer call %d refused although the reserve is free", i)
		}
	}
	if ok, _ := l.Reserve(3, BuyerInitiated); ok {
		t.Fatal("51st call in a minute was allowed")
	}
}

func TestLimiterPerConnectionBudget(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	l := NewLimiter(LimiterConfig{GlobalRPM: 600, GlobalBuyerReserve: 10, ConnRPM: 50, ConnBuyerReserve: 10, Now: clock.now})
	for i := 0; i < 40; i++ {
		if ok, _ := l.Reserve(7, Background); !ok {
			t.Fatalf("call %d refused", i)
		}
	}
	if ok, _ := l.Reserve(7, Background); ok {
		t.Fatal("one connection took more than its background budget")
	}
	if ok, _ := l.Reserve(8, Background); !ok {
		t.Fatal("another connection was throttled by connection 7")
	}
}

func TestLimiterWindowSlides(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	l := newTestLimiter(clock)
	for i := 0; i < 40; i++ {
		l.Reserve(int64(1+i%2), Background)
	}
	if ok, _ := l.Reserve(1, Background); ok {
		t.Fatal("expected refusal")
	}
	clock.advance(61 * time.Second)
	if ok, _ := l.Reserve(1, Background); !ok {
		t.Fatal("budget did not recover after a minute")
	}
}

func TestLimiterPausesOnLowRemaining(t *testing.T) {
	for _, tc := range []struct {
		name          string
		remaining     int
		have          bool
		status        int
		retryAfter    time.Duration
		wantPaused    bool
		wantWaitAtMax time.Duration
	}{
		{"plenty left", 40, true, 200, 0, false, 0},
		{"at the threshold", 5, true, 200, 0, true, time.Minute},
		{"below the threshold", 0, true, 200, 0, true, time.Minute},
		{"header absent", 0, false, 200, 0, false, 0},
		{"429 without retry-after", 30, true, 429, 0, true, time.Minute},
		{"429 with retry-after", 30, true, 429, 7 * time.Second, true, 7 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 20, 0, time.UTC)}
			l := newTestLimiter(clock)
			l.Observe(tc.remaining, tc.have, tc.status, tc.retryAfter)
			ok, wait := l.Reserve(1, BuyerInitiated)
			if ok == tc.wantPaused {
				t.Fatalf("Reserve ok=%v, want paused=%v", ok, tc.wantPaused)
			}
			if tc.wantPaused && (wait <= 0 || wait > tc.wantWaitAtMax) {
				t.Fatalf("wait = %v, want in (0, %v]", wait, tc.wantWaitAtMax)
			}
		})
	}
}

func TestLimiterPauseAppliesToAllConnectionsAndPriorities(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 20, 0, time.UTC)}
	l := newTestLimiter(clock)
	l.Observe(0, true, 200, 0)
	for _, p := range []Priority{Background, BuyerInitiated} {
		for _, conn := range []int64{1, 2, 0} {
			if ok, _ := l.Reserve(conn, p); ok {
				t.Fatalf("conn %d priority %d allowed during a pause", conn, p)
			}
		}
	}
	clock.advance(41 * time.Second) // past the next minute boundary
	if ok, _ := l.Reserve(1, BuyerInitiated); !ok {
		t.Fatal("still paused after the minute boundary")
	}
}
