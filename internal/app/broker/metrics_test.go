package broker_test

import (
	"sync"
	"testing"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
)

// ── Atomic correctness ────────────────────────────────────────────────────────

func TestMetrics_AtomicCounters(t *testing.T) {
	m := appbroker.NewBrokerMetrics()
	const n = 1000

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); m.RecordPublish("tp", epoch) }()
		go func() { defer wg.Done(); m.RecordAck("tp") }()
		go func() { defer wg.Done(); m.RecordNack("tp") }()
	}
	wg.Wait()

	snap := m.Snapshot(epoch)
	if snap.MessagesPublished != n {
		t.Errorf("published: want %d got %d", n, snap.MessagesPublished)
	}
	if snap.MessagesAcked != n {
		t.Errorf("acked: want %d got %d", n, snap.MessagesAcked)
	}
	if snap.MessagesNacked != n {
		t.Errorf("nacked: want %d got %d", n, snap.MessagesNacked)
	}
}

// ── Throughput window ─────────────────────────────────────────────────────────

func TestMetrics_Throughput_Window(t *testing.T) {
	m := appbroker.NewBrokerMetrics()
	base := epoch

	// record 10 publishes at t=0
	for i := 0; i < 10; i++ {
		m.RecordPublish("tp-thr", base)
	}

	// throughput at t=0: 10 msgs / 10s = 1.0
	got := m.Throughput("tp-thr", base)
	if got < 0.9 || got > 1.1 {
		t.Errorf("expected ~1.0 msg/s, got %.2f", got)
	}

	// advance past the window — old entries should be trimmed
	future := base.Add(15 * time.Second)
	got = m.Throughput("tp-thr", future)
	if got != 0 {
		t.Errorf("expected 0 msg/s after window expired, got %.2f", got)
	}
}

// ── Snapshot immutability ─────────────────────────────────────────────────────

func TestMetrics_Snapshot_Immutable(t *testing.T) {
	m := appbroker.NewBrokerMetrics()
	m.RecordPublish("tp-snap", epoch)
	m.RecordDLQ("tp-snap.dlq")

	snap1 := m.Snapshot(epoch)
	// mutate the returned maps — must not affect subsequent snapshots
	snap1.TopicBufferDepth["tp-snap"] = 9999
	snap1.DLQDepth["tp-snap.dlq"] = 9999

	snap2 := m.Snapshot(epoch)
	if snap2.TopicBufferDepth["tp-snap"] == 9999 {
		t.Error("snapshot TopicBufferDepth was not a defensive copy")
	}
	if snap2.DLQDepth["tp-snap.dlq"] == 9999 {
		t.Error("snapshot DLQDepth was not a defensive copy")
	}
}

// ── Subscriber gauge ──────────────────────────────────────────────────────────

func TestMetrics_Subscribers(t *testing.T) {
	m := appbroker.NewBrokerMetrics()
	m.AddSubscriber("tp-sub")
	m.AddSubscriber("tp-sub")
	m.RemoveSubscriber("tp-sub")

	snap := m.Snapshot(epoch)
	if snap.SubscribersActive != 1 {
		t.Errorf("expected 1 active subscriber, got %d", snap.SubscribersActive)
	}
}

// ── Reset after Stop/Start ────────────────────────────────────────────────────

func TestMetrics_Reset(t *testing.T) {
	m := appbroker.NewBrokerMetrics()
	for i := 0; i < 5; i++ {
		m.RecordPublish("tp-r", epoch)
		m.RecordAck("tp-r")
	}

	m.Reset()

	snap := m.Snapshot(epoch)
	if snap.MessagesPublished != 0 || snap.MessagesAcked != 0 {
		t.Errorf("expected all counters = 0 after Reset, got published=%d acked=%d",
			snap.MessagesPublished, snap.MessagesAcked)
	}
}
