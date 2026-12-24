package workspacehealth

import (
	"sync"
	"time"
)

// CBState represents the three-state circuit breaker FSM.
type CBState string

const (
	CBClosed   CBState = "closed"
	CBOpen     CBState = "open"
	CBHalfOpen CBState = "half_open"
)

const (
	defaultThreshold    = 3
	defaultResetTimeout = 30 * time.Second
)

// CircuitBreaker guards a workspace probe path with a three-state FSM.
// All state mutations are protected by a sync.Mutex so concurrent probe
// goroutines (from CompositeProbePort) cannot corrupt the state.
type CircuitBreaker struct {
	WorkspaceID  string
	State        CBState
	Failures     int
	Threshold    int
	ResetTimeout time.Duration
	OpenedAt     time.Time
	Clock        func() time.Time // injectable for tests; nil → time.Now

	mu sync.Mutex
}

// NewCircuitBreaker creates a CircuitBreaker in the CLOSED state with
// default threshold=3 and resetTimeout=30s.
func NewCircuitBreaker(workspaceID string) *CircuitBreaker {
	return &CircuitBreaker{
		WorkspaceID:  workspaceID,
		State:        CBClosed,
		Threshold:    defaultThreshold,
		ResetTimeout: defaultResetTimeout,
	}
}

// AllowProbe returns false only when the breaker is OPEN. CLOSED and
// HALF_OPEN both permit probe execution.
func (cb *CircuitBreaker) AllowProbe() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.State != CBOpen
}

// Record applies a probe result to the FSM. Returns true when the state
// changed as a result (triggers a persistence flush by the caller).
func (cb *CircuitBreaker) Record(result ProbeResult) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if result.Status == StatusHealthy {
		return cb.recordSuccess()
	}
	return cb.recordFailure()
}

func (cb *CircuitBreaker) recordSuccess() bool {
	switch cb.State {
	case CBHalfOpen:
		cb.State = CBClosed
		cb.Failures = 0
		return true
	case CBClosed:
		cb.Failures = 0
		return false
	default: // CBOpen — success ignored while fully open
		return false
	}
}

func (cb *CircuitBreaker) recordFailure() bool {
	switch cb.State {
	case CBClosed:
		cb.Failures++
		if cb.Failures >= cb.Threshold {
			cb.State = CBOpen
			cb.OpenedAt = cb.now()
			return true
		}
		return false
	case CBHalfOpen:
		cb.State = CBOpen
		cb.OpenedAt = cb.now()
		return true
	default: // CBOpen — already tripped, no change
		return false
	}
}

func (cb *CircuitBreaker) now() time.Time {
	if cb.Clock != nil {
		return cb.Clock()
	}
	return time.Now()
}

// TryAutoReset transitions the breaker from OPEN to HALF_OPEN when
// ResetTimeout has elapsed since OpenedAt. Returns true if transitioned.
// Call this before AllowProbe in the periodic health-check loop.
func (cb *CircuitBreaker) TryAutoReset(now time.Time) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.State != CBOpen {
		return false
	}
	if now.Before(cb.OpenedAt.Add(cb.ResetTimeout)) {
		return false
	}
	cb.State = CBHalfOpen
	return true
}
