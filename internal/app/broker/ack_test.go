package broker_test

import (
	"context"
	"testing"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

func newAckMsg(t *testing.T, id, topic string, seq uint64) domain.Message {
	t.Helper()
	msg, err := domain.NewMessage(id, topic, []byte("body"), nil, seq, epoch)
	if err != nil {
		t.Fatalf("NewMessage: %v", err)
	}
	return msg
}

// ── auto-nack on deadline ─────────────────────────────────────────────────────

func TestAckProtocol_AutoNack_OnDeadline(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	cfg := appbroker.AckProtocolConfig{
		MaxRetries:  1,
		AckDeadline: 30 * time.Millisecond,
	}
	ap := appbroker.NewAckProtocol(cfg, dlq, clk)

	msg := newAckMsg(t, "m-deadline", "events.test", 1)

	// handler never calls Ack/Nack — deadline fires
	handler := func(_ context.Context, _ *appbroker.MessageContext) {
		time.Sleep(200 * time.Millisecond)
	}

	_ = ap.Deliver(context.Background(), handler, msg)

	entries, _ := dlq.List("events.test.dlq")
	if len(entries) != 1 {
		t.Errorf("expected 1 DLQ entry after deadline nack, got %d", len(entries))
	}
	if entries[0].Reason() != "deadline exceeded" {
		t.Errorf("unexpected reason: %q", entries[0].Reason())
	}
}

// ── MaxRetries → DLQ ─────────────────────────────────────────────────────────

func TestAckProtocol_MaxRetries_SendsToDLQ(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	cfg := appbroker.AckProtocolConfig{
		MaxRetries:  3,
		AckDeadline: time.Second,
	}
	ap := appbroker.NewAckProtocol(cfg, dlq, clk)

	msg := newAckMsg(t, "m-retry", "events.order", 2)
	calls := 0

	handler := func(_ context.Context, mc *appbroker.MessageContext) {
		calls++
		mc.Nack("always fail")
	}

	err := ap.Deliver(context.Background(), handler, msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 3 {
		t.Errorf("expected 3 handler calls (MaxRetries), got %d", calls)
	}

	entries, _ := dlq.List("events.order.dlq")
	if len(entries) != 1 {
		t.Errorf("expected 1 DLQ entry, got %d", len(entries))
	}
}

// ── Ack stops retries ─────────────────────────────────────────────────────────

func TestAckProtocol_Ack_StopsRetry(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	cfg := appbroker.AckProtocolConfig{MaxRetries: 3, AckDeadline: time.Second}
	ap := appbroker.NewAckProtocol(cfg, dlq, clk)

	msg := newAckMsg(t, "m-ack", "events.ack", 3)
	calls := 0
	handler := func(_ context.Context, mc *appbroker.MessageContext) {
		calls++
		mc.Ack()
	}

	if err := ap.Deliver(context.Background(), handler, msg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Errorf("Ack should stop after 1 call, got %d", calls)
	}
	entries, _ := dlq.List("events.ack.dlq")
	if len(entries) != 0 {
		t.Error("DLQ must be empty after successful Ack")
	}
}

// ── DLQDepthLimit ─────────────────────────────────────────────────────────────

func TestDLQRepo_DepthLimit(t *testing.T) {
	dlq := appbroker.NewInMemoryDLQRepo(map[string]int{"tp-lim.dlq": 2})
	clk := &fixedClock{now: epoch}

	for i := 1; i <= 2; i++ {
		msg := newAckMsg(t, "m-lim", "tp-lim", uint64(i))
		dl, _ := domain.NewDeadLetter(
			"dl-"+string(rune('0'+i)), "tp-lim.dlq", msg, "fail", 3,
			time.Hour, clk,
		)
		if err := dlq.Append(dl); err != nil {
			t.Fatalf("unexpected error on entry %d: %v", i, err)
		}
	}

	// 3rd entry should fail
	msg := newAckMsg(t, "m-lim", "tp-lim", 3)
	dl, _ := domain.NewDeadLetter("dl-3", "tp-lim.dlq", msg, "fail", 3, time.Hour, clk)
	if err := dlq.Append(dl); err != appbroker.ErrDLQFull {
		t.Errorf("expected ErrDLQFull, got %v", err)
	}
}

// ── DLQList ───────────────────────────────────────────────────────────────────

func TestDLQRepo_List(t *testing.T) {
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	clk := &fixedClock{now: epoch}

	for i := uint64(1); i <= 3; i++ {
		msg := newAckMsg(t, "m-list", "tp-list", i)
		dl, _ := domain.NewDeadLetter(
			"dl-list-"+string(rune('0'+i)), "tp-list.dlq", msg,
			"reason", 3, time.Hour, clk,
		)
		_ = dlq.Append(dl)
	}

	entries, err := dlq.List("tp-list.dlq")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Errorf("expected 3 entries, got %d", len(entries))
	}

	// different topic → empty
	other, _ := dlq.List("other.dlq")
	if len(other) != 0 {
		t.Errorf("expected 0 entries for unrelated topic, got %d", len(other))
	}
}
