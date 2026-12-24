package broker

import (
	"sync"
	"sync/atomic"
	"time"
)

const throughputWindow = 10 * time.Second

// MetricsSnapshot is an immutable point-in-time view of broker metrics.
// No pointer fields — callers cannot mutate internal state through it.
type MetricsSnapshot struct {
	MessagesPublished int64
	MessagesAcked     int64
	MessagesNacked    int64
	MessagesDLQ       int64
	SubscribersActive int64
	// TopicBufferDepth maps topicID → approximate channel buffer fill.
	TopicBufferDepth map[string]int64
	// DLQDepth maps dlqTopicID → entry count.
	DLQDepth map[string]int64
	// Throughput maps topicID → messages/s over the last 10s window.
	Throughput map[string]float64
}

// topicMetrics holds per-topic atomic counters and a sliding publish window.
type topicMetrics struct {
	published    atomic.Int64
	acked        atomic.Int64
	nacked       atomic.Int64
	dlq          atomic.Int64
	bufferDepth  atomic.Int64
	subscribers  atomic.Int64

	mu          sync.Mutex
	windowTimes []time.Time // timestamps of publishes in the last 10s
}

func (tm *topicMetrics) recordPublish(now time.Time) {
	tm.published.Add(1)
	tm.mu.Lock()
	tm.windowTimes = append(tm.windowTimes, now)
	tm.mu.Unlock()
}

func (tm *topicMetrics) throughput(now time.Time) float64 {
	cutoff := now.Add(-throughputWindow)
	tm.mu.Lock()
	defer tm.mu.Unlock()
	// trim stale entries
	i := 0
	for i < len(tm.windowTimes) && tm.windowTimes[i].Before(cutoff) {
		i++
	}
	tm.windowTimes = tm.windowTimes[i:]
	return float64(len(tm.windowTimes)) / throughputWindow.Seconds()
}

// BrokerMetrics is a thread-safe, in-memory metrics store for the broker.
// All record operations use atomic ops or fine-grained mutexes — no global lock.
type BrokerMetrics struct {
	globalSubscribers atomic.Int64

	mu     sync.RWMutex
	topics map[string]*topicMetrics // keyed by topicID
	dlqs   map[string]*atomic.Int64 // keyed by dlqTopicID
}

// NewBrokerMetrics constructs an empty metrics store.
func NewBrokerMetrics() *BrokerMetrics {
	return &BrokerMetrics{
		topics: make(map[string]*topicMetrics),
		dlqs:   make(map[string]*atomic.Int64),
	}
}

func (m *BrokerMetrics) topicFor(topicID string) *topicMetrics {
	m.mu.RLock()
	tm, ok := m.topics[topicID]
	m.mu.RUnlock()
	if ok {
		return tm
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if tm, ok = m.topics[topicID]; ok {
		return tm
	}
	tm = &topicMetrics{}
	m.topics[topicID] = tm
	return tm
}

func (m *BrokerMetrics) dlqFor(dlqTopicID string) *atomic.Int64 {
	m.mu.RLock()
	c, ok := m.dlqs[dlqTopicID]
	m.mu.RUnlock()
	if ok {
		return c
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok = m.dlqs[dlqTopicID]; ok {
		return c
	}
	c = &atomic.Int64{}
	m.dlqs[dlqTopicID] = c
	return c
}

// RecordPublish records a message published to topicID.
func (m *BrokerMetrics) RecordPublish(topicID string, now time.Time) {
	m.topicFor(topicID).recordPublish(now)
}

// RecordAck records a successful acknowledgment for topicID.
func (m *BrokerMetrics) RecordAck(topicID string) {
	m.topicFor(topicID).acked.Add(1)
}

// RecordNack records a failed delivery for topicID.
func (m *BrokerMetrics) RecordNack(topicID string) {
	m.topicFor(topicID).nacked.Add(1)
}

// RecordDLQ records a message sent to the DLQ for dlqTopicID.
func (m *BrokerMetrics) RecordDLQ(dlqTopicID string) {
	m.topicFor(dlqTopicID).dlq.Add(1)
	m.dlqFor(dlqTopicID).Add(1)
}

// SetBufferDepth updates the approximate fill level for topicID's dispatch inbox.
func (m *BrokerMetrics) SetBufferDepth(topicID string, depth int64) {
	m.topicFor(topicID).bufferDepth.Store(depth)
}

// AddSubscriber increments the active subscriber count for topicID.
func (m *BrokerMetrics) AddSubscriber(topicID string) {
	m.topicFor(topicID).subscribers.Add(1)
	m.globalSubscribers.Add(1)
}

// RemoveSubscriber decrements the active subscriber count for topicID.
func (m *BrokerMetrics) RemoveSubscriber(topicID string) {
	m.topicFor(topicID).subscribers.Add(-1)
	m.globalSubscribers.Add(-1)
}

// Throughput returns messages/s for topicID over the last 10s window.
func (m *BrokerMetrics) Throughput(topicID string, now time.Time) float64 {
	return m.topicFor(topicID).throughput(now)
}

// Snapshot returns an immutable point-in-time copy of all metrics.
// No payload data is included — only counters and gauge values.
func (m *BrokerMetrics) Snapshot(now time.Time) MetricsSnapshot {
	m.mu.RLock()
	topicIDs := make([]string, 0, len(m.topics))
	for id := range m.topics {
		topicIDs = append(topicIDs, id)
	}
	dlqIDs := make([]string, 0, len(m.dlqs))
	for id := range m.dlqs {
		dlqIDs = append(dlqIDs, id)
	}
	m.mu.RUnlock()

	var totalPublished, totalAcked, totalNacked, totalDLQ int64
	bufDepth := make(map[string]int64, len(topicIDs))
	throughput := make(map[string]float64, len(topicIDs))

	for _, id := range topicIDs {
		tm := m.topicFor(id)
		totalPublished += tm.published.Load()
		totalAcked += tm.acked.Load()
		totalNacked += tm.nacked.Load()
		totalDLQ += tm.dlq.Load()
		bufDepth[id] = tm.bufferDepth.Load()
		throughput[id] = tm.throughput(now)
	}

	dlqDepth := make(map[string]int64, len(dlqIDs))
	for _, id := range dlqIDs {
		dlqDepth[id] = m.dlqFor(id).Load()
	}

	return MetricsSnapshot{
		MessagesPublished: totalPublished,
		MessagesAcked:     totalAcked,
		MessagesNacked:    totalNacked,
		MessagesDLQ:       totalDLQ,
		SubscribersActive: m.globalSubscribers.Load(),
		TopicBufferDepth:  bufDepth,
		DLQDepth:          dlqDepth,
		Throughput:        throughput,
	}
}

// Reset clears all counters — called by BrokerEngine on Stop()+Start() cycle.
func (m *BrokerMetrics) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.topics = make(map[string]*topicMetrics)
	m.dlqs = make(map[string]*atomic.Int64)
	m.globalSubscribers.Store(0)
}
