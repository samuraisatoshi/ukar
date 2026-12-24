package broker_test

import (
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// fixedClock implements broker.Clock with a pinned time.
type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

var epoch = time.Date(2026, 6, 3, 0, 0, 0, 0, time.UTC)
var clk = fixedClock{t: epoch}

// ── Message ──────────────────────────────────────────────────────────────────

func TestMessage_Immutable(t *testing.T) {
	payload := []byte("hello")
	headers := map[string]string{"x-src": "test"}
	msg, err := broker.NewMessage("id-1", "events.order", payload, headers, 1, epoch)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// mutating the original slices/maps must not affect stored state
	payload[0] = 'X'
	headers["x-src"] = "MUTATED"

	if msg.Payload()[0] != 'h' {
		t.Error("payload was not defensively copied")
	}
	if msg.Headers()["x-src"] != "test" {
		t.Error("headers were not defensively copied")
	}

	// getters themselves return copies
	p1 := msg.Payload()
	p1[0] = 'Z'
	if msg.Payload()[0] != 'h' {
		t.Error("Payload() must return a fresh copy each call")
	}
}

func TestMessage_Validation(t *testing.T) {
	tests := []struct {
		name      string
		id        string
		topicName string
		seq       uint64
		wantErr   bool
	}{
		{"valid", "id-1", "t.topic", 1, false},
		{"empty id", "", "t.topic", 1, true},
		{"empty topic", "id-1", "", 1, true},
		{"zero seq", "id-1", "t.topic", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := broker.NewMessage(tc.id, tc.topicName, nil, nil, tc.seq, epoch)
			if (err != nil) != tc.wantErr {
				t.Errorf("wantErr=%v got=%v", tc.wantErr, err)
			}
		})
	}
}

// ── Topic ─────────────────────────────────────────────────────────────────────

func TestTopic_Deactivate_Idempotent(t *testing.T) {
	cfg := broker.TopicConfig{ReplayWindow: time.Minute, MaxPayloadBytes: 1024}
	tp, err := broker.NewTopic("tp-1", "ws-1", cfg, epoch)
	if err != nil {
		t.Fatal(err)
	}

	if tp.Status() != broker.TopicStatusActive {
		t.Fatal("expected active after construction")
	}

	if err := tp.Deactivate(); err != nil {
		t.Fatalf("first Deactivate: %v", err)
	}
	if tp.Status() != broker.TopicStatusInactive {
		t.Error("expected inactive after Deactivate")
	}

	if err := tp.Deactivate(); err == nil {
		t.Error("second Deactivate should return ErrTopicAlreadyInactive")
	}
}

func TestTopic_ValidatePayload(t *testing.T) {
	cfg := broker.TopicConfig{MaxPayloadBytes: 4}
	tp, _ := broker.NewTopic("tp-2", "ws-1", cfg, epoch)

	if err := tp.ValidatePayload([]byte("hi")); err != nil {
		t.Error("small payload should pass")
	}
	if err := tp.ValidatePayload([]byte("toolong")); err == nil {
		t.Error("oversized payload should fail")
	}
}

func TestTopic_StatusThreadSafe(t *testing.T) {
	tp, _ := broker.NewTopic("tp-3", "ws-1", broker.TopicConfig{}, epoch)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			_ = tp.Status()
		}
		close(done)
	}()
	for i := 0; i < 1000; i++ {
		_ = tp.Status()
	}
	<-done
}

// ── Subscription ──────────────────────────────────────────────────────────────

func TestSubscription_Advance_Idempotent(t *testing.T) {
	sub, err := broker.NewSubscription("sub-1", "tp-1", broker.RoleSubscriber, time.Second, epoch)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Offset() != 0 {
		t.Fatal("initial offset must be 0")
	}

	// advance forward
	if err := sub.Advance(5); err != nil {
		t.Fatal(err)
	}
	if sub.Offset() != 5 {
		t.Errorf("expected offset 5, got %d", sub.Offset())
	}

	// advance to same seq — idempotent, no error
	if err := sub.Advance(5); err != nil {
		t.Error("Advance to same seq must be idempotent (no error)")
	}
	if sub.Offset() != 5 {
		t.Error("offset must not change when Advance called with equal seq")
	}

	// advance backwards — idempotent, no error, no change
	if err := sub.Advance(3); err != nil {
		t.Error("Advance backwards must be idempotent (no error)")
	}
	if sub.Offset() != 5 {
		t.Error("offset must not move backwards")
	}

	// zero seq
	if err := sub.Advance(0); err == nil {
		t.Error("Advance(0) must return ErrInvalidSeq")
	}
}

func TestSubscription_InvalidRole(t *testing.T) {
	_, err := broker.NewSubscription("s-1", "tp-1", "god-mode", time.Second, epoch)
	if err == nil {
		t.Error("unknown role should be rejected")
	}
}

// ── DeadLetter ────────────────────────────────────────────────────────────────

func TestDeadLetter_IsExpired(t *testing.T) {
	msg, _ := broker.NewMessage("m-1", "events.fail", nil, nil, 1, epoch)
	dl, err := broker.NewDeadLetter("dl-1", "tp-1", msg, "processing error", 3, time.Hour, clk)
	if err != nil {
		t.Fatal(err)
	}

	if dl.IsExpired(epoch) {
		t.Error("should not be expired at creation time")
	}
	if dl.IsExpired(epoch.Add(30 * time.Minute)) {
		t.Error("should not be expired before TTL")
	}
	if !dl.IsExpired(epoch.Add(2 * time.Hour)) {
		t.Error("should be expired after TTL")
	}
}

func TestDeadLetter_Validation(t *testing.T) {
	msg, _ := broker.NewMessage("m-1", "events.fail", nil, nil, 1, epoch)

	if _, err := broker.NewDeadLetter("", "tp-1", msg, "reason", 1, time.Hour, clk); err == nil {
		t.Error("empty id must be rejected")
	}
	if _, err := broker.NewDeadLetter("dl-1", "", msg, "reason", 1, time.Hour, clk); err == nil {
		t.Error("empty topicID must be rejected")
	}
	if _, err := broker.NewDeadLetter("dl-1", "tp-1", msg, "", 1, time.Hour, clk); err == nil {
		t.Error("empty reason must be rejected")
	}
}
