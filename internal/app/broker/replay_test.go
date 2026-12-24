package broker_test

import (
	"context"
	"testing"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// fakePub captures published messages for assertions.
type fakePub struct {
	msgs []domain.Message
}

func (f *fakePub) Publish(msg domain.Message) error {
	f.msgs = append(f.msgs, msg)
	return nil
}

func seedDLQ(t *testing.T, dlq appbroker.DLQRepo, clk domain.Clock, topicBase string, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		seq := uint64(i)
		msg, _ := domain.NewMessage(
			"orig-"+topicBase+"-"+string(rune('0'+i)),
			topicBase,
			[]byte("body"),
			nil,
			seq,
			epoch,
		)
		dl, _ := domain.NewDeadLetter(
			"dl-"+topicBase+"-"+string(rune('0'+i)),
			topicBase+".dlq",
			msg,
			"processing error",
			3,
			time.Hour,
			clk,
		)
		if err := dlq.Append(dl); err != nil {
			t.Fatalf("seed DLQ: %v", err)
		}
	}
}

// ── AllMessages replay ────────────────────────────────────────────────────────

func TestReplay_AllMessages(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	pub := &fakePub{}
	svc := appbroker.NewReplayService(dlq, pub, clk)

	seedDLQ(t, dlq, clk, "events.order", 3)

	result, err := svc.DLQReplay(context.Background(), "events.order.dlq", appbroker.AllMessages())
	if err != nil {
		t.Fatalf("DLQReplay: %v", err)
	}
	if result.Replayed != 3 {
		t.Errorf("expected 3 replayed, got %d", result.Replayed)
	}
	if result.Skipped != 0 {
		t.Errorf("expected 0 skipped, got %d", result.Skipped)
	}
	if len(pub.msgs) != 3 {
		t.Errorf("expected 3 published, got %d", len(pub.msgs))
	}
}

// ── X-Replay header + topic passthrough (admin does NOT receive directly) ─────

func TestReplay_HeaderAndTopicPreserved(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	pub := &fakePub{}
	svc := appbroker.NewReplayService(dlq, pub, clk)

	seedDLQ(t, dlq, clk, "events.pay", 1)

	_, err := svc.DLQReplay(context.Background(), "events.pay.dlq", appbroker.AllMessages())
	if err != nil {
		t.Fatal(err)
	}
	if len(pub.msgs) != 1 {
		t.Fatal("expected 1 published message")
	}
	msg := pub.msgs[0]
	// must go to original topic, not DLQ topic (admin never receives directly)
	if msg.TopicName() != "events.pay" {
		t.Errorf("expected topic 'events.pay', got %q", msg.TopicName())
	}
	if msg.Headers()["X-Replay"] != "true" {
		t.Error("expected X-Replay: true header")
	}
}

// ── ByIDs filter ──────────────────────────────────────────────────────────────

func TestReplay_ByIDs(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	pub := &fakePub{}
	svc := appbroker.NewReplayService(dlq, pub, clk)

	seedDLQ(t, dlq, clk, "events.item", 3)

	filter := appbroker.ByIDs([]string{"dl-events.item-1", "dl-events.item-3"})
	result, err := svc.DLQReplay(context.Background(), "events.item.dlq", filter)
	if err != nil {
		t.Fatal(err)
	}
	if result.Replayed != 2 {
		t.Errorf("expected 2 replayed, got %d", result.Replayed)
	}
	if result.Skipped != 1 {
		t.Errorf("expected 1 skipped, got %d", result.Skipped)
	}
}

// ── AfterTimestamp filter ─────────────────────────────────────────────────────

func TestReplay_AfterTimestamp(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	pub := &fakePub{}
	svc := appbroker.NewReplayService(dlq, pub, clk)

	// seed 2 messages at epoch, then advance clock, seed 1 more
	seedDLQ(t, dlq, clk, "events.ts", 2)
	clk.Advance(time.Hour)

	msg3, _ := domain.NewMessage("orig-ts-3", "events.ts", nil, nil, 3, epoch.Add(time.Hour))
	dl3, _ := domain.NewDeadLetter("dl-ts-3", "events.ts.dlq", msg3, "fail", 1, time.Hour, clk)
	_ = dlq.Append(dl3)

	filter := appbroker.AfterTimestamp(epoch.Add(30 * time.Minute))
	result, err := svc.DLQReplay(context.Background(), "events.ts.dlq", filter)
	if err != nil {
		t.Fatal(err)
	}
	if result.Replayed != 1 {
		t.Errorf("expected 1 replayed (after timestamp), got %d", result.Replayed)
	}
}

// ── DLQClear preserves pending entries ───────────────────────────────────────

func TestReplay_DLQClear_PreservesPending(t *testing.T) {
	clk := &fixedClock{now: epoch}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	pub := &fakePub{}
	svc := appbroker.NewReplayService(dlq, pub, clk)

	seedDLQ(t, dlq, clk, "events.clear", 3)

	// only replay 2 of the 3
	filter := appbroker.ByIDs([]string{"dl-events.clear-1", "dl-events.clear-2"})
	_, _ = svc.DLQReplay(context.Background(), "events.clear.dlq", filter)

	cleared, err := svc.DLQClear("events.clear.dlq")
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 2 {
		t.Errorf("expected 2 cleared, got %d", cleared)
	}

	// entry 3 must still be in the DLQ
	remaining, _ := dlq.List("events.clear.dlq")
	if len(remaining) != 1 {
		t.Errorf("expected 1 pending entry preserved, got %d", len(remaining))
	}
	if remaining[0].ID() != "dl-events.clear-3" {
		t.Errorf("wrong entry preserved: %q", remaining[0].ID())
	}
}
