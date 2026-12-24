package agentregistry

import (
	"errors"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var (
	ErrInvalidRoutingToken = errors.New("agentscheduler: routing token not found or already consumed")
	ErrRoutingTokenExpired = errors.New("agentscheduler: routing token has expired")
)

// RoutingToken is a single-use capability token that routes a caller to a
// specific AgentInstance.
type RoutingToken struct {
	ID         agentregistry.HandoffID
	InstanceID agentregistry.InstanceID
	ProfileID  agentregistry.AgentProfileID
	ExpiresAt  time.Time
}

// InMemoryRoutingCache stores routing tokens with TTL. Each token is
// consumed exactly once (delete-on-read).
type InMemoryRoutingCache struct {
	mu     sync.Mutex
	tokens map[agentregistry.HandoffID]RoutingToken
}

// NewInMemoryRoutingCache constructs InMemoryRoutingCache.
func NewInMemoryRoutingCache() *InMemoryRoutingCache {
	return &InMemoryRoutingCache{tokens: make(map[agentregistry.HandoffID]RoutingToken)}
}

// Store saves a routing token.
func (c *InMemoryRoutingCache) Store(t RoutingToken) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokens[t.ID] = t
}

// Consume retrieves and deletes a token (single-use).
// Returns ErrInvalidRoutingToken if not found, ErrRoutingTokenExpired if past TTL.
func (c *InMemoryRoutingCache) Consume(id agentregistry.HandoffID, now time.Time) (RoutingToken, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	t, ok := c.tokens[id]
	if !ok {
		return RoutingToken{}, ErrInvalidRoutingToken
	}
	delete(c.tokens, id)

	if now.After(t.ExpiresAt) {
		return RoutingToken{}, ErrRoutingTokenExpired
	}
	return t, nil
}

// Purge removes all tokens whose TTL has expired.
func (c *InMemoryRoutingCache) Purge(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, t := range c.tokens {
		if now.After(t.ExpiresAt) {
			delete(c.tokens, id)
		}
	}
}
