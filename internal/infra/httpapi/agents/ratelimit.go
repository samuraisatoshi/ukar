package agentshttp

import (
	"sync"
	"time"
)

// tokenBucket is a simple per-key token bucket rate limiter.
type tokenBucket struct {
	mu       sync.Mutex
	buckets  map[string]*bucket
	capacity int
	refillAt time.Duration
}

type bucket struct {
	tokens   int
	lastSeen time.Time
}

func newTokenBucket(capacity int, refillAt time.Duration) *tokenBucket {
	return &tokenBucket{
		buckets:  make(map[string]*bucket),
		capacity: capacity,
		refillAt: refillAt,
	}
}

func (tb *tokenBucket) Allow(key string, now time.Time) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	b, ok := tb.buckets[key]
	if !ok {
		b = &bucket{tokens: tb.capacity, lastSeen: now}
		tb.buckets[key] = b
	}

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
