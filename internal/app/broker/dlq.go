package broker

import (
	"errors"
	"sync"

	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// ErrDLQFull is returned by DLQRepo.Append when the topic's DLQDepthLimit is exceeded.
var ErrDLQFull = errors.New("broker: DLQ depth limit reached for topic")

// DLQRepo is the port for persisting dead-lettered messages.
// The in-process implementation is InMemoryDLQRepo; a Postgres adapter
// will satisfy this interface in the infra layer.
type DLQRepo interface {
	// Append stores a DeadLetter entry. Returns ErrDLQFull when DLQDepthLimit
	// is exceeded for the entry's topic.
	Append(dl *domain.DeadLetter) error
	// List returns all non-expired dead letters for topicID.
	List(topicID string) ([]*domain.DeadLetter, error)
	// Delete removes a dead letter by ID (used after successful replay).
	Delete(id string) error
}

// InMemoryDLQRepo is a thread-safe in-process DLQ store used in tests
// and as a fallback when Postgres is unavailable.
type InMemoryDLQRepo struct {
	mu    sync.RWMutex
	store map[string][]*domain.DeadLetter // keyed by topicID
	caps  map[string]int                  // DLQDepthLimit per topicID (0 = unlimited)
}

// NewInMemoryDLQRepo creates an empty store. Pass depthLimits to enforce per-topic caps.
func NewInMemoryDLQRepo(depthLimits map[string]int) *InMemoryDLQRepo {
	caps := make(map[string]int, len(depthLimits))
	for k, v := range depthLimits {
		caps[k] = v
	}
	return &InMemoryDLQRepo{
		store: make(map[string][]*domain.DeadLetter),
		caps:  caps,
	}
}

func (r *InMemoryDLQRepo) Append(dl *domain.DeadLetter) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	topicID := dl.TopicID()
	limit := r.caps[topicID]
	if limit > 0 && len(r.store[topicID]) >= limit {
		return ErrDLQFull
	}
	r.store[topicID] = append(r.store[topicID], dl)
	return nil
}

func (r *InMemoryDLQRepo) List(topicID string) ([]*domain.DeadLetter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := r.store[topicID]
	out := make([]*domain.DeadLetter, len(entries))
	copy(out, entries)
	return out, nil
}

func (r *InMemoryDLQRepo) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for topicID, entries := range r.store {
		for i, e := range entries {
			if e.ID() == id {
				r.store[topicID] = append(entries[:i], entries[i+1:]...)
				return nil
			}
		}
	}
	return nil
}
