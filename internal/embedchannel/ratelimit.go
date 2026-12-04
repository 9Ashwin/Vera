package embedchannel

import (
	"context"
	"fmt"
	"time"

	"github.com/9Ashwin/vera/internal/coord"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	globalMinuteFactor = 20
	globalMinuteFloor  = 120
	rlKeyPrefix        = "vera:embed:rl:"
)

// RateLimiter enforces three atomic rate limits per Embed Channel:
// per-IP per-minute, channel-wide per-minute, and channel-wide daily cap.
type RateLimiter struct {
	core *coord.Limiter
	now  func() time.Time
}

// NewRateLimiter creates an atomic Redis Lua (or in-memory fallback) rate limiter.
func NewRateLimiter(rdb *redis.Client) *RateLimiter {
	rl := &RateLimiter{
		core: coord.NewLimiter(rdb),
		now:  time.Now,
	}
	rl.core.SetClock(func() time.Time {
		if rl.now != nil {
			return rl.now()
		}
		return time.Now()
	})
	return rl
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

	if !l.core.Allow(ctx, fmt.Sprintf("%smin:%s:%s", rlKeyPrefix, chID.String(), clientIP), int64(perIPPerMin), time.Minute) {
		return false, "rate limit exceeded"
	}
	if !l.core.Allow(ctx, fmt.Sprintf("%sgmin:%s", rlKeyPrefix, chID.String()), int64(GlobalPerMinuteCap(perIPPerMin)), time.Minute) {
		return false, "channel rate limit exceeded"
	}
	if !l.core.Allow(ctx, fmt.Sprintf("%sday:%s", rlKeyPrefix, chID.String()), int64(perDayCap), 24*time.Hour) {
		return false, "daily request limit exceeded"
	}
	return true, ""
}
