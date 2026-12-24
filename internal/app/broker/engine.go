package broker

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// Config tunes the BrokerEngine.
type Config struct {
	// RingBufferCap is the max messages retained per topic for replay (default 1024).
	RingBufferCap int
	// SubscriberBufCap is the per-subscriber delivery channel capacity (default 64).
	SubscriberBufCap int
	// PublishTimeout is how long Publish waits when the inbox is full (default 5s).
	PublishTimeout time.Duration
	// TTLCleanInterval controls how often the TTLCleaner sweeps (default 30s).
	TTLCleanInterval time.Duration
	// MessageTTL is the age after which buffered messages are purged (default 10min).
	MessageTTL time.Duration
}

func (c *Config) withDefaults() Config {
	out := *c
	if out.RingBufferCap <= 0 {
		out.RingBufferCap = 1024
	}
	if out.SubscriberBufCap <= 0 {
		out.SubscriberBufCap = 64
	}
	if out.PublishTimeout <= 0 {
		out.PublishTimeout = 5 * time.Second
	}
	if out.TTLCleanInterval <= 0 {
		out.TTLCleanInterval = 30 * time.Second
	}
	if out.MessageTTL <= 0 {
		out.MessageTTL = 10 * time.Minute
	}
	return out
}

// BrokerEngine is the in-process event bus.
// One goroutine per registered topic handles fan-out; a TTLCleaner goroutine
// periodically purges stale messages from ring buffers.
// BrokerEngine is safe for concurrent use after Start().
type BrokerEngine struct {
	cfg     Config
	clock   domain.Clock
	running atomic.Bool

	mu          sync.RWMutex
	dispatchers map[string]*topicDispatcher // keyed by topic ID

	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// NewBrokerEngine constructs a stopped engine. Call Start() before Publish.
func NewBrokerEngine(cfg Config, clock domain.Clock) *BrokerEngine {
	return &BrokerEngine{
		cfg:         cfg.withDefaults(),
		clock:       clock,
		dispatchers: make(map[string]*topicDispatcher),
	}
}

// Start begins the TTLCleaner background goroutine.
// It is idempotent — calling Start on a running engine is a no-op.
func (e *BrokerEngine) Start(ctx context.Context) {
	if e.running.Swap(true) {
		return
	}
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(1)
	go e.ttlCleanerLoop(ctx)
}

// Stop gracefully shuts down the engine: cancels the context, drains all
// topic dispatchers, then closes subscriber channels.
func (e *BrokerEngine) Stop() {
	if !e.running.Swap(false) {
		return
	}
	e.cancel()
	e.wg.Wait() // wait for TTLCleaner

	e.mu.Lock()
	dispatchers := make([]*topicDispatcher, 0, len(e.dispatchers))
	for _, d := range e.dispatchers {
		dispatchers = append(dispatchers, d)
	}
	e.mu.Unlock()

	for _, d := range dispatchers {
		d.stop()
	}
}

// RegisterTopic adds a topic to the engine and starts its dispatch goroutine.
// Returns ErrTopicExists if already registered.
func (e *BrokerEngine) RegisterTopic(t *domain.Topic) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.dispatchers[t.ID()]; exists {
		return ErrTopicExists
	}
	d := newTopicDispatcher(t, e.cfg.RingBufferCap)
	e.dispatchers[t.ID()] = d
	d.start()
	return nil
}

// Publish sends msg to the named topic's dispatch goroutine.
// Blocks up to PublishTimeout if the topic's inbox is full.
// Returns ErrTopicNotFound, ErrBrokerNotRunning, or ErrPublishTimeout.
func (e *BrokerEngine) Publish(msg domain.Message) error {
	if !e.running.Load() {
		return ErrBrokerNotRunning
	}
	e.mu.RLock()
	d, ok := e.dispatchers[msg.TopicName()]
	e.mu.RUnlock()
	if !ok {
		return ErrTopicNotFound
	}

	timer := time.NewTimer(e.cfg.PublishTimeout)
	defer timer.Stop()
	select {
	case d.inbox <- msg:
		return nil
	case <-timer.C:
		return ErrPublishTimeout
	}
}

// Subscribe returns a channel that receives messages published to topicID
// after the subscription's current offset.
func (e *BrokerEngine) Subscribe(topicID, subscriptionID string) (<-chan domain.Message, error) {
	if !e.running.Load() {
		return nil, ErrBrokerNotRunning
	}
	e.mu.RLock()
	d, ok := e.dispatchers[topicID]
	e.mu.RUnlock()
	if !ok {
		return nil, ErrTopicNotFound
	}
	ch := d.subscribe(subscriptionID, e.cfg.SubscriberBufCap)
	return ch, nil
}

// Unsubscribe removes a subscriber and closes its delivery channel.
func (e *BrokerEngine) Unsubscribe(topicID, subscriptionID string) error {
	e.mu.RLock()
	d, ok := e.dispatchers[topicID]
	e.mu.RUnlock()
	if !ok {
		return ErrTopicNotFound
	}
	d.unsubscribe(subscriptionID)
	return nil
}

// Replay returns buffered messages for topicID with Seq > afterSeq.
func (e *BrokerEngine) Replay(topicID string, afterSeq uint64) ([]domain.Message, error) {
	e.mu.RLock()
	d, ok := e.dispatchers[topicID]
	e.mu.RUnlock()
	if !ok {
		return nil, ErrTopicNotFound
	}
	return d.ring.since(afterSeq), nil
}

func (e *BrokerEngine) ttlCleanerLoop(ctx context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(e.cfg.TTLCleanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cutoff := e.clock.Now().Add(-e.cfg.MessageTTL)
			e.mu.RLock()
			dispatchers := make([]*topicDispatcher, 0, len(e.dispatchers))
			for _, d := range e.dispatchers {
				dispatchers = append(dispatchers, d)
			}
			e.mu.RUnlock()
			for _, d := range dispatchers {
				d.ring.purgeBefore(cutoff)
			}
		}
	}
}
