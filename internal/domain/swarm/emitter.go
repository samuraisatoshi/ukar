package swarm

import (
	"context"
	"errors"
	"sync"
)

// subscriberBuffer is the capacity of each subscriber channel. Once full,
// further events for that subscriber are dropped so Emit never blocks.
const subscriberBuffer = 64

// ErrEmitterClosed is returned by Emit after the emitter has been closed.
var ErrEmitterClosed = errors.New("swarm: emitter is closed")

// SwarmEmitter is an in-process publish/subscribe primitive for SwarmEvents.
type SwarmEmitter interface {
	// Emit broadcasts event to every subscriber of event.WorkerID without
	// blocking the caller. A subscriber whose buffer is full drops the event.
	Emit(ctx context.Context, event SwarmEvent) error
	// Subscribe registers a receiver for workerID, returning a receive-only
	// channel and an unsubscribe func that closes and removes the channel.
	Subscribe(workerID WorkerID) (<-chan SwarmEvent, func())
	// Close shuts the emitter down, closing every subscriber channel.
	Close()
}

// InMemoryEmitter is a goroutine-safe SwarmEmitter backed by buffered channels.
// Subscribers are keyed by WorkerID; an event is routed to the subscribers of
// its own WorkerID.
type InMemoryEmitter struct {
	mu     sync.RWMutex
	subs   map[WorkerID][]chan SwarmEvent
	closed bool
}

// NewInMemoryEmitter constructs an empty InMemoryEmitter ready for use.
func NewInMemoryEmitter() *InMemoryEmitter {
	return &InMemoryEmitter{subs: make(map[WorkerID][]chan SwarmEvent)}
}

// Emit broadcasts event to all current subscribers of event.WorkerID. Delivery
// is non-blocking: a subscriber with a full buffer silently drops the event.
func (e *InMemoryEmitter) Emit(ctx context.Context, event SwarmEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.closed {
		return ErrEmitterClosed
	}
	for _, ch := range e.subs[event.WorkerID] {
		select {
		case ch <- event:
		default:
			// Subscriber buffer is full — drop to keep Emit non-blocking.
		}
	}
	return nil
}

// Subscribe registers a new buffered channel for workerID. The returned
// unsubscribe func is idempotent: it closes and removes the channel once.
// Subscribing on a closed emitter yields an already-closed channel.
func (e *InMemoryEmitter) Subscribe(workerID WorkerID) (<-chan SwarmEvent, func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ch := make(chan SwarmEvent, subscriberBuffer)
	if e.closed {
		close(ch)
		return ch, func() {}
	}
	e.subs[workerID] = append(e.subs[workerID], ch)

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			chans := e.subs[workerID]
			for i, c := range chans {
				if c == ch {
					e.subs[workerID] = append(chans[:i], chans[i+1:]...)
					close(ch)
					break
				}
			}
			if len(e.subs[workerID]) == 0 {
				delete(e.subs, workerID)
			}
		})
	}
	return ch, unsubscribe
}

// Close marks the emitter closed and closes every subscriber channel. It is
// safe to call multiple times.
func (e *InMemoryEmitter) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	for id, chans := range e.subs {
		for _, ch := range chans {
			close(ch)
		}
		delete(e.subs, id)
	}
}
