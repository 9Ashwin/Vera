// Package coord provides shared fixed-window rate limiting (Redis Lua with in-memory fallback)
// and atomic Redis CAS lease helpers.
package coord

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const memoryPruneThreshold = 1024

var (
	luaFixedWindowIncr = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)
	luaRenewLock = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0
`)
	luaReleaseLock = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("DEL", KEYS[1])
end
return 0
`)
)

type memCounter struct {
	count   int64
	resetAt time.Time
}

// Limiter enforces fixed-window counters via atomic Redis Lua with automatic
// in-memory fallback when Redis is nil or transiently unavailable.
type Limiter struct {
	rdb    *redis.Client
	mu     sync.Mutex
	clock  func() time.Time
	memory map[string]memCounter
}

// NewLimiter constructs a Limiter backed by rdb (or in-memory when rdb is nil).
func NewLimiter(rdb *redis.Client) *Limiter {
	return &Limiter{
		rdb:    rdb,
		clock:  time.Now,
		memory: make(map[string]memCounter),
	}
}

// SetClock overrides the clock used by in-memory rate-limit windows (for deterministic tests).
func (l *Limiter) SetClock(fn func() time.Time) {
	if l == nil || fn == nil {
		return
	}
	l.mu.Lock()
	l.clock = fn
	l.mu.Unlock()
}

// Allow checks and increments the counter for key within window against limit.
// Non-positive limit or window disables enforcement and returns true.
func (l *Limiter) Allow(ctx context.Context, key string, limit int64, window time.Duration) bool {
	if l == nil || limit <= 0 || window <= 0 {
		return true
	}
	if l.rdb != nil {
		count, err := luaFixedWindowIncr.Run(ctx, l.rdb, []string{key}, window.Milliseconds()).Int64()
		if err == nil {
			return count <= limit
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock()
	if len(l.memory) > memoryPruneThreshold {
		maps.DeleteFunc(l.memory, func(_ string, c memCounter) bool {
			return !now.Before(c.resetAt)
		})
	}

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

// TryAcquireLease atomically acquires a distributed lease key via Redis SET NX PX.
// Returns true when rdb is nil so single-node tests and deployments run unblocked.
func TryAcquireLease(ctx context.Context, rdb *redis.Client, key, ownerToken string, ttl time.Duration) bool {
	if rdb == nil {
		return true
	}
	ok, err := rdb.SetNX(ctx, key, ownerToken, ttl).Result()
	return err == nil && ok
}

// ReleaseLock deletes key only if its value matches ownerToken.
func ReleaseLock(ctx context.Context, rdb *redis.Client, key, ownerToken string) (bool, error) {
	if rdb == nil {
		return true, nil
	}
	res, err := luaReleaseLock.Run(ctx, rdb, []string{key}, ownerToken).Int64()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

// RenewLock extends key's TTL only if its value matches ownerToken.
func RenewLock(ctx context.Context, rdb *redis.Client, key, ownerToken string, ttl time.Duration) (bool, error) {
	if rdb == nil {
		return true, nil
	}
	res, err := luaRenewLock.Run(ctx, rdb, []string{key}, ownerToken, ttl.Milliseconds()).Int64()
	if err != nil {
		return false, err
	}
	return res == 1, nil
}
