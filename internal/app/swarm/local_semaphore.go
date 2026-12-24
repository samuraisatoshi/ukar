package swarmapp

import (
	"fmt"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// DefaultLocalPoolLimit is the default max concurrent local inference workers
// when no explicit limit is configured (aligned with MAX_LOCAL = 2 in Spock).
const DefaultLocalPoolLimit = 2

// LocalPoolSemaphore guards local unified-memory inference workers (Magnitude,
// Ollama) so parallel workers do not exhaust GPU memory or starve embeddings.
type LocalPoolSemaphore struct {
	mu      sync.Mutex
	limit   int
	holders map[string]struct{}
}

// NewLocalPoolSemaphore returns a semaphore capped at limit. Values <= 0 use DefaultLocalPoolLimit.
func NewLocalPoolSemaphore(limit int) *LocalPoolSemaphore {
	if limit <= 0 {
		limit = DefaultLocalPoolLimit
	}
	return &LocalPoolSemaphore{limit: limit, holders: make(map[string]struct{})}
}

// NewLocalPoolSemaphoreWithReserve caps local workers to max(1, totalBudget-embeddingReserve)
// so embedding jobs keep their reserved GPU headroom.
func NewLocalPoolSemaphoreWithReserve(totalBudget, embeddingReserve int) *LocalPoolSemaphore {
	if embeddingReserve < 0 {
		embeddingReserve = 0
	}
	effective := totalBudget - embeddingReserve
	if effective < 1 {
		effective = 1
	}
	return NewLocalPoolSemaphore(effective)
}

// Acquire claims one local slot for workerID. It is idempotent if workerID already
// holds a slot, and returns swarm.ErrLocalPoolFull when the pool is saturated.
func (s *LocalPoolSemaphore) Acquire(workerID string) error {
	if workerID == "" {
		return fmt.Errorf("swarm: local semaphore acquire requires workerID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.holders[workerID]; ok {
		return nil
	}
	if len(s.holders) >= s.limit {
		return fmt.Errorf("%w (active=%d, limit=%d)", swarm.ErrLocalPoolFull, len(s.holders), s.limit)
	}
	s.holders[workerID] = struct{}{}
	return nil
}

// Release frees the slot held by workerID. Releasing an unheld ID is a safe no-op.
func (s *LocalPoolSemaphore) Release(workerID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.holders, workerID)
}

// Active reports the number of currently occupied local slots.
func (s *LocalPoolSemaphore) Active() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.holders)
}

// Limit reports the maximum concurrent local slots allowed.
func (s *LocalPoolSemaphore) Limit() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.limit
}

// Has reports whether workerID currently holds a local slot.
func (s *LocalPoolSemaphore) Has(workerID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.holders[workerID]
	return ok
}
