// Package agentops provides the in-memory implementation of domain/agentops.SmalltalkRepository.
package agentops

import (
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/agentops"
)

// MemoryRepository implements agentops.SmalltalkRepository using in-process memory.
// State resets on process restart. Safe for concurrent use.
type MemoryRepository struct {
	mu    sync.RWMutex
	state agentops.SmalltalkState
}

// NewMemoryRepository constructs a MemoryRepository with default state.
func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{}
}

// compile-time assertion
var _ agentops.SmalltalkRepository = (*MemoryRepository)(nil)

// GetState returns the current state.
func (r *MemoryRepository) GetState() agentops.SmalltalkState {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.state
}

// SetState replaces the current state.
func (r *MemoryRepository) SetState(state agentops.SmalltalkState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state = state
}
