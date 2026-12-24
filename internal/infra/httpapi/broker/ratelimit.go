package brokerhttp

import (
	"sync"
	"time"
)

// tokenBucket is a simple per-key token bucket rate limiter.
type tokenBucket struct {
	mu       sync.Mutex
	buckets  map[string]*bucket
	capacity int
	refillAt time.Duration // tokens refill after this duration (1 token per interval)
}

type bucket struct {
	tokens   int
	lastSeen time.Time
}

// newTokenBucket creates a rate limiter with given capacity and refill interval.
// capacity=1, refillAt=10s → 1 request per 10 seconds per key.
func newTokenBucket(capacity int, refillAt time.Duration) *tokenBucket {
	return &tokenBucket{
		buckets:  make(map[string]*bucket),
		capacity: capacity,
		refillAt: refillAt,
	}
}

// Allow returns true if the key is within rate limit, consuming one token.
func (tb *tokenBucket) Allow(key string, now time.Time) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	b, ok := tb.buckets[key]
	if !ok {
		b = &bucket{tokens: tb.capacity, lastSeen: now}
		tb.buckets[key] = b
	}

	// Refill tokens based on elapsed time.
	elapsed := now.Sub(b.lastSeen)
	refills := int(elapsed / tb.refillAt)
	if refills > 0 {
		b.tokens += refills
		if b.tokens > tb.capacity {
			b.tokens = tb.capacity
		}
		b.lastSeen = b.lastSeen.Add(time.Duration(refills) * tb.refillAt)
	}

	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}
