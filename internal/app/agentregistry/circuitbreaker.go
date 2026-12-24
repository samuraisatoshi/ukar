package agentregistry

import (
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

const (
	cbFailureThreshold = 3
	cbResetTimeout     = 30 * time.Second
)

type cbState int

const (
	cbClosed   cbState = iota
	cbOpen     cbState = iota
	cbHalfOpen cbState = iota
)

type cbEntry struct {
	state    cbState
	failures int
	openedAt time.Time
}

// CircuitBreakerService is an in-memory circuit breaker per AgentProfileID.
// closed → open (3 failures) → half-open (after 30s) → closed (on success).
type CircuitBreakerService struct {
	mu      sync.RWMutex
	entries map[agentregistry.AgentProfileID]*cbEntry
	clock   agentregistry.Clock
}

// NewCircuitBreakerService constructs CircuitBreakerService.
func NewCircuitBreakerService(clock agentregistry.Clock) *CircuitBreakerService {
	return &CircuitBreakerService{
		entries: make(map[agentregistry.AgentProfileID]*cbEntry),
		clock:   clock,
	}
}

// IsOpen returns true when the circuit is open for profileID.
func (cb *CircuitBreakerService) IsOpen(profileID agentregistry.AgentProfileID) bool {
	cb.mu.RLock()
	e, ok := cb.entries[profileID]
	cb.mu.RUnlock()
	if !ok {
		return false
	}
	if e.state == cbOpen && cb.clock.Now().Sub(e.openedAt) >= cbResetTimeout {
		cb.mu.Lock()
		e.state = cbHalfOpen
		cb.mu.Unlock()
		return false
	}
	return e.state == cbOpen
}

// RecordFailure records a failure and returns true if the circuit just opened.
func (cb *CircuitBreakerService) RecordFailure(profileID agentregistry.AgentProfileID) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	e, ok := cb.entries[profileID]
	if !ok {
		e = &cbEntry{}
		cb.entries[profileID] = e
	}
	e.failures++
	if e.state != cbOpen && e.failures >= cbFailureThreshold {
		e.state = cbOpen
		e.openedAt = cb.clock.Now()
		return true
	}
	return false
}

// RecordSuccess resets the circuit to closed.
func (cb *CircuitBreakerService) RecordSuccess(profileID agentregistry.AgentProfileID) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if e, ok := cb.entries[profileID]; ok {
		e.state = cbClosed
		e.failures = 0
	}
}
