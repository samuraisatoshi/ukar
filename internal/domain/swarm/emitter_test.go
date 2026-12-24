package swarm

import (
	"context"
	"testing"
	"time"
)

func mustWorkerID(t *testing.T, v string) WorkerID {
	t.Helper()
	id, err := NewWorkerID(v)
	if err != nil {
		t.Fatalf("NewWorkerID(%q): %v", v, err)
	}
	return id
}

// AC1: Emit broadcasts to subscribers and reaches the channel.
func TestEmitDeliversToSubscriber(t *testing.T) {
	e := NewInMemoryEmitter()
	defer e.Close()
	w := mustWorkerID(t, "w1")
	ch, unsub := e.Subscribe(w)
	defer unsub()

	evt := SwarmEvent{ID: "e1", WorkerID: w, Kind: EventWorkerStarted}
	if err := e.Emit(context.Background(), evt); err != nil {
		t.Fatalf("Emit: %v", err)
	}
	select {
	case got := <-ch:
		if got.ID != "e1" {
			t.Fatalf("got event ID %q, want e1", got.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
}

// AC1: a full subscriber buffer drops events without blocking the emitter.
func TestEmitDropsWhenBufferFull(t *testing.T) {
	e := NewInMemoryEmitter()
	defer e.Close()
	w := mustWorkerID(t, "w1")
	ch, unsub := e.Subscribe(w)
	defer unsub()

	done := make(chan struct{})
	go func() {
		// Emit far more than the buffer; none of these must block.
		for i := 0; i < subscriberBuffer+50; i++ {
			_ = e.Emit(context.Background(), SwarmEvent{WorkerID: w, Kind: EventWorkerProgressed})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Emit blocked when subscriber buffer was full")
	}

	if got := len(ch); got != subscriberBuffer {
		t.Fatalf("buffered %d events, want %d (excess must be dropped)", got, subscriberBuffer)
	}
}

// AC2: after unsubscribe, no further events arrive on the channel.
func TestNoEventsAfterUnsubscribe(t *testing.T) {
	e := NewInMemoryEmitter()
	defer e.Close()
	w := mustWorkerID(t, "w1")
	ch, unsub := e.Subscribe(w)

	unsub()
	unsub() // idempotent: second call must not panic.

	if err := e.Emit(context.Background(), SwarmEvent{WorkerID: w, Kind: EventWorkerStarted}); err != nil {
		t.Fatalf("Emit after unsubscribe: %v", err)
	}
	if _, open := <-ch; open {
		t.Fatal("received an event after unsubscribe")
	}
}

// Close closes every subscriber channel and Emit then reports closed.
func TestCloseClosesSubscribersAndBlocksEmit(t *testing.T) {
	e := NewInMemoryEmitter()
	w := mustWorkerID(t, "w1")
	ch, _ := e.Subscribe(w)

	e.Close()
	e.Close() // idempotent.

	if _, open := <-ch; open {
		t.Fatal("subscriber channel still open after Close")
	}
	if err := e.Emit(context.Background(), SwarmEvent{WorkerID: w, Kind: EventWorkerStarted}); err != ErrEmitterClosed {
		t.Fatalf("Emit after Close: got %v, want ErrEmitterClosed", err)
	}
}
