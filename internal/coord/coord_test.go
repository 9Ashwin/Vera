package coord

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiterInMemoryAndWindowRollover(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1_700_000_000, 0)
	lim := NewLimiter(nil)
	lim.SetClock(func() time.Time { return now })

	if !lim.Allow(ctx, "k1", 2, time.Minute) {
		t.Fatal("first request should be allowed")
	}
	if !lim.Allow(ctx, "k1", 2, time.Minute) {
		t.Fatal("second request should be allowed")
	}
	if lim.Allow(ctx, "k1", 2, time.Minute) {
		t.Fatal("third request within window should be blocked")
	}

	now = now.Add(61 * time.Second)
	if !lim.Allow(ctx, "k1", 2, time.Minute) {
		t.Fatal("request after window rollover should be allowed")
	}
	if !lim.Allow(ctx, "k1", 0, time.Minute) {
		t.Fatal("non-positive limit should bypass throttling")
	}
}

func TestLimiterPrunesExpiredKeysAboveThreshold(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1_700_000_000, 0)
	lim := NewLimiter(nil)
	lim.SetClock(func() time.Time { return now })

	for i := range memoryPruneThreshold + 10 {
		lim.Allow(ctx, fmt.Sprintf("old-%d", i), 5, time.Second)
	}
	now = now.Add(2 * time.Second)
	lim.Allow(ctx, "fresh", 5, time.Second)

	lim.mu.Lock()
	n := len(lim.memory)
	lim.mu.Unlock()
	if n != 1 {
		t.Fatalf("expected expired keys pruned down to 1 active entry, got %d", n)
	}
}

func TestNilRedisLocksNoop(t *testing.T) {
	ctx := t.Context()
	ok, err := RenewLock(ctx, nil, "lock:1", "tok", time.Second)
	if err != nil || !ok {
		t.Fatalf("nil redis RenewLock = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = ReleaseLock(ctx, nil, "lock:1", "tok")
	if err != nil || !ok {
		t.Fatalf("nil redis ReleaseLock = (%v, %v), want (true, nil)", ok, err)
	}
}
