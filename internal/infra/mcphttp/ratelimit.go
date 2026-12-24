package mcphttp

import (
	"log/slog"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultRateLimitRPM is the default per-API-key request rate limit per minute.
	DefaultRateLimitRPM = 120
	// DefaultRateLimitBurst is the default token-bucket burst size per API key.
	DefaultRateLimitBurst = 30
	defaultMaxBuckets     = 2048
	staleBucketTTL        = 15 * time.Minute
)

type tokenBucket struct {
	tokens   float64
	lastSeen time.Time
}

// RateLimiter enforces a bounded per-API-key token bucket rate limit.
// A nil or disabled (rpm <= 0) limiter allows every request.
type RateLimiter struct {
	mu         sync.Mutex
	clock      func() time.Time
	ratePerSec float64
	burst      float64
	maxBuckets int
	buckets    map[string]*tokenBucket
}

// NewRateLimiter constructs a token-bucket RateLimiter.
// When rpm <= 0, the returned limiter is disabled and always allows requests.
func NewRateLimiter(rpm int, burst int, clock func() time.Time) *RateLimiter {
	if rpm <= 0 {
		return nil
	}
	if burst <= 0 {
		burst = rpm
	}
	if clock == nil {
		clock = time.Now
	}
	return &RateLimiter{
		clock:      clock,
		ratePerSec: float64(rpm) / 60.0,
		burst:      float64(burst),
		maxBuckets: defaultMaxBuckets,
		buckets:    make(map[string]*tokenBucket),
	}
}

// RateLimitFromEnv builds a RateLimiter from UKAR_MCP_RATE_LIMIT_RPM (default 120,
// 0 disables) and UKAR_MCP_RATE_LIMIT_BURST (default 30, capped to rpm when smaller).
func RateLimitFromEnv(logger *slog.Logger) *RateLimiter {
	rpm := DefaultRateLimitRPM
	if raw := strings.TrimSpace(os.Getenv("UKAR_MCP_RATE_LIMIT_RPM")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			if logger != nil {
				logger.Warn("mcphttp: invalid UKAR_MCP_RATE_LIMIT_RPM, using default", "value", raw, "default", DefaultRateLimitRPM)
			}
		} else {
			rpm = v
		}
	}
	if rpm == 0 {
		return nil
	}
	burst := DefaultRateLimitBurst
	if raw := strings.TrimSpace(os.Getenv("UKAR_MCP_RATE_LIMIT_BURST")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			if logger != nil {
				logger.Warn("mcphttp: invalid UKAR_MCP_RATE_LIMIT_BURST, using default", "value", raw, "default", DefaultRateLimitBurst)
			}
		} else {
			burst = v
		}
	}
	if burst > rpm {
		burst = rpm
	}
	return NewRateLimiter(rpm, burst, nil)
}

// Allow consumes one token for key. When denied, retryAfterSec reports the
// minimum number of seconds until a full token refills.
func (rl *RateLimiter) Allow(key string) (bool, int) {
	if rl == nil || rl.ratePerSec <= 0 || key == "" {
		return true, 0
	}
	now := rl.clock().UTC()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	b, ok := rl.buckets[key]
	if !ok {
		if rl.maxBuckets > 0 && len(rl.buckets) >= rl.maxBuckets {
			rl.evictStaleOrOldestLocked(now)
		}
		rl.buckets[key] = &tokenBucket{tokens: rl.burst - 1, lastSeen: now}
		return true, 0
	}

	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(rl.burst, b.tokens+elapsed*rl.ratePerSec)
		b.lastSeen = now
	}
	if b.tokens >= 1 {
		b.tokens -= 1
		return true, 0
	}
	needed := (1 - b.tokens) / rl.ratePerSec
	retry := int(math.Ceil(needed))
	if retry < 1 {
		retry = 1
	}
	return false, retry
}

func (rl *RateLimiter) evictStaleOrOldestLocked(now time.Time) {
	for k, b := range rl.buckets {
		if now.Sub(b.lastSeen) > staleBucketTTL {
			delete(rl.buckets, k)
		}
	}
	if len(rl.buckets) < rl.maxBuckets {
		return
	}
	var oldestKey string
	var oldestAt time.Time
	first := true
	for k, b := range rl.buckets {
		if first || b.lastSeen.Before(oldestAt) || (b.lastSeen.Equal(oldestAt) && k < oldestKey) {
			oldestKey = k
			oldestAt = b.lastSeen
			first = false
		}
	}
	if !first {
		delete(rl.buckets, oldestKey)
	}
}
