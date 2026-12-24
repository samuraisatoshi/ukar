package agentregistry_test

import (
	"context"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// Regression for CD-A2A-HANDOFF-SPECIALIST-STUCK: FindPendingTimedOut existed
// and was tested at the repo layer, but no service ever called it — a handoff
// whose target never acknowledges stayed pending forever. HandoffTimeoutService
// mirrors HeartbeatService's sweep pattern to close that gap.

func TestHandoffTimeoutService_SweepOnce_MarksPastDeadlinePending(t *testing.T) {
	clock := &mutableClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	handoffs := newFakeHandoffRepo()
	handoffs.store["h-1"] = domain.HandoffRequest{
		ID:               "h-1",
		TargetInstanceID: "inst-1",
		Status:           domain.HandoffStatusPending,
		AckDeadline:      clock.t.Add(-time.Minute), // already past
	}

	svc := appregistry.NewHandoffTimeoutService(handoffs, clock)
	svc.SweepOnce(context.Background())

	got := handoffs.store["h-1"]
	if got.Status != domain.HandoffStatusTimeout {
		t.Errorf("expected handoff marked timeout, got status=%q", got.Status)
	}
}

func TestHandoffTimeoutService_SweepOnce_LeavesFutureDeadlineAlone(t *testing.T) {
	clock := &mutableClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	handoffs := newFakeHandoffRepo()
	handoffs.store["h-2"] = domain.HandoffRequest{
		ID:               "h-2",
		TargetInstanceID: "inst-1",
		Status:           domain.HandoffStatusPending,
		AckDeadline:      clock.t.Add(5 * time.Minute), // still in the future
	}

	svc := appregistry.NewHandoffTimeoutService(handoffs, clock)
	svc.SweepOnce(context.Background())

	got := handoffs.store["h-2"]
	if got.Status != domain.HandoffStatusPending {
		t.Errorf("expected handoff still pending, got status=%q", got.Status)
	}
}

func TestHandoffTimeoutService_SweepOnce_IgnoresAlreadyCompleted(t *testing.T) {
	clock := &mutableClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	handoffs := newFakeHandoffRepo()
	handoffs.store["h-3"] = domain.HandoffRequest{
		ID:               "h-3",
		TargetInstanceID: "inst-1",
		Status:           domain.HandoffStatusCompleted,
		AckDeadline:      clock.t.Add(-time.Minute),
	}

	svc := appregistry.NewHandoffTimeoutService(handoffs, clock)
	svc.SweepOnce(context.Background())

	got := handoffs.store["h-3"]
	if got.Status != domain.HandoffStatusCompleted {
		t.Errorf("expected completed handoff untouched, got status=%q", got.Status)
	}
}
