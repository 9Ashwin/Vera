package embedchannel

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	globalMinuteFactor = 20
	globalMinuteFloor  = 120
	rlKeyPrefix        = "vera:embed:rl:"
)

var luaFixedWindowIncr = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

type memCounter struct {
	count   int
	resetAt time.Time
}

// RateLimiter enforces three atomic rate limits per Embed Channel:
// per-IP per-minute, channel-wide per-minute, and channel-wide daily cap.
type RateLimiter struct {
	rdb *redis.Client
	now func() time.Time

	mu     sync.Mutex
	memory map[string]memCounter
}

// NewRateLimiter creates an atomic Redis Lua (or in-memory fallback) rate limiter.
func NewRateLimiter(rdb *redis.Client) *RateLimiter {
	return &RateLimiter{
		rdb:    rdb,
		now:    time.Now,
		memory: make(map[string]memCounter),
	}
}

// GlobalPerMinuteCap returns the aggregate channel-wide per-minute budget from perIPCap.
func GlobalPerMinuteCap(perIPCap int) int {
	if perIPCap <= 0 {
		perIPCap = 30
	}
	return max(perIPCap*globalMinuteFactor, globalMinuteFloor)
}

// Allow checks all three quotas atomically for an incoming public embed request.
func (l *RateLimiter) Allow(ctx context.Context, chID uuid.UUID, clientIP string, perIPPerMin, perDayCap int) (bool, string) {
	if perIPPerMin <= 0 {
		perIPPerMin = 30
	}
	if perDayCap <= 0 {
		perDayCap = 10000
	}
	if clientIP == "" {
		clientIP = "unknown"
	}

	if !l.allowKey(ctx, fmt.Sprintf("%smin:%s:%s", rlKeyPrefix, chID.String(), clientIP), time.Minute, perIPPerMin) {
		return false, "rate limit exceeded"
	}
	if !l.allowKey(ctx, fmt.Sprintf("%sgmin:%s", rlKeyPrefix, chID.String()), time.Minute, GlobalPerMinuteCap(perIPPerMin)) {
		return false, "channel rate limit exceeded"
	}
	if !l.allowKey(ctx, fmt.Sprintf("%sday:%s", rlKeyPrefix, chID.String()), 24*time.Hour, perDayCap) {
		return false, "daily request limit exceeded"
	}
	return true, ""
}

func (l *RateLimiter) allowKey(ctx context.Context, key string, window time.Duration, limit int) bool {
	if l.rdb != nil {
		count, err := luaFixedWindowIncr.Run(ctx, l.rdb, []string{key}, window.Milliseconds()).Int()
		if err == nil {
			return count <= limit
		}
		// Fall through to in-memory counter if Redis is transiently unreachable.
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cur, ok := l.memory[key]
	if !ok || !now.Before(cur.resetAt) {
		l.memory[key] = memCounter{
			count:   1,
			resetAt: now.Add(window),
		}
		return 1 <= limit
	}
	cur.count++
	l.memory[key] = cur
	return cur.count <= limit
}
