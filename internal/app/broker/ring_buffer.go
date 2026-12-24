package broker

import (
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// ringBuffer is a fixed-capacity, thread-safe circular buffer of Messages.
// When full, the oldest unread entry is overwritten (drop-oldest policy).
type ringBuffer struct {
	mu   sync.Mutex
	buf  []broker.Message
	head int // next write position
	len  int
	cap  int
}

func newRingBuffer(capacity int) *ringBuffer {
	return &ringBuffer{
		buf: make([]broker.Message, capacity),
		cap: capacity,
	}
}

// push adds a message, overwriting the oldest entry when full.
func (r *ringBuffer) push(msg broker.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf[r.head] = msg
	r.head = (r.head + 1) % r.cap
	if r.len < r.cap {
		r.len++
	}
}

// since returns all messages with Seq > afterSeq in insertion order.
func (r *ringBuffer) since(afterSeq uint64) []broker.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.len == 0 {
		return nil
	}
	tail := (r.head - r.len + r.cap) % r.cap
	out := make([]broker.Message, 0, r.len)
	for i := 0; i < r.len; i++ {
		idx := (tail + i) % r.cap
		if r.buf[idx].Seq() > afterSeq {
			out = append(out, r.buf[idx])
		}
	}
	return out
}

// purgeBefore removes messages whose OccurredAt is before the cutoff.
// Returns the number of messages removed.
func (r *ringBuffer) purgeBefore(cutoff time.Time) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.len == 0 {
		return 0
	}
	tail := (r.head - r.len + r.cap) % r.cap
	fresh := make([]broker.Message, 0, r.len)
	for i := 0; i < r.len; i++ {
		idx := (tail + i) % r.cap
		if !r.buf[idx].OccurredAt().Before(cutoff) {
			fresh = append(fresh, r.buf[idx])
		}
	}
	removed := r.len - len(fresh)
	copy(r.buf, fresh)
	r.head = len(fresh) % r.cap
	r.len = len(fresh)
	return removed
}
