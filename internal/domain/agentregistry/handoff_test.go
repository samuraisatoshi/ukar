package agentregistry_test

import (
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var validHandoffID = domain.HandoffID("550e8400-e29b-41d4-a716-446655440001")

func newHandoff() domain.HandoffRequest {
	return domain.HandoffRequest{
		ID:               validHandoffID,
		WorkItemID:       "CD-001",
		SourceAgentID:    "orchestrator",
		TargetInstanceID: validUUIDv4,
		Instructions:     "implement feature",
		Status:           domain.HandoffStatusPending,
		SentAt:           fixedNow.Add(-1 * time.Minute),
		AckDeadline:      fixedNow.Add(2 * time.Minute),
	}
}

func TestHandoffID_Validate(t *testing.T) {
	cases := []struct {
		id    domain.HandoffID
		valid bool
	}{
		{"550e8400-e29b-41d4-a716-446655440001", true},
		{"", false},
		{"bad", false},
	}
	for _, tc := range cases {
		err := tc.id.Validate()
		if tc.valid && err != nil {
			t.Errorf("Validate(%q): unexpected error: %v", tc.id, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("Validate(%q): expected error, got nil", tc.id)
		}
	}
}

func TestHandoff_HappyPath(t *testing.T) {
	h := newHandoff()
	clk := domainClock{t: fixedNow}

	if err := h.Acknowledge(clk); err != nil {
		t.Fatalf("Acknowledge: %v", err)
	}
	if h.Status != domain.HandoffStatusAcknowledged {
		t.Errorf("want acknowledged, got %q", h.Status)
	}
	if h.AckedAt.IsZero() {
		t.Error("AckedAt not set after Acknowledge")
	}

	if err := h.Complete(clk); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if h.Status != domain.HandoffStatusCompleted {
		t.Errorf("want completed, got %q", h.Status)
	}
	if h.CompletedAt.IsZero() {
		t.Error("CompletedAt not set after Complete")
	}
}

func TestHandoff_Acknowledge_FromCompleted_Errors(t *testing.T) {
	h := newHandoff()
	clk := domainClock{t: fixedNow}
	_ = h.Acknowledge(clk)
	_ = h.Complete(clk)

	err := h.Acknowledge(clk)
	if !errors.Is(err, domain.ErrInvalidHandoffTransition) {
		t.Errorf("want ErrInvalidHandoffTransition, got %v", err)
	}
}

func TestHandoff_MarkTimeout(t *testing.T) {
	h := newHandoff()
	if err := h.MarkTimeout(); err != nil {
		t.Fatalf("MarkTimeout from pending: %v", err)
	}
	if h.Status != domain.HandoffStatusTimeout {
		t.Errorf("want timeout, got %q", h.Status)
	}

	// Cannot timeout an already-completed handoff
	clk := domainClock{t: fixedNow}
	h2 := newHandoff()
	_ = h2.Acknowledge(clk)
	_ = h2.Complete(clk)
	if err := h2.MarkTimeout(); !errors.Is(err, domain.ErrInvalidHandoffTransition) {
		t.Errorf("timeout from completed: want ErrInvalidHandoffTransition, got %v", err)
	}
}

func TestHandoff_Retry(t *testing.T) {
	h := newHandoff()
	_ = h.MarkTimeout()

	clk := domainClock{t: fixedNow}
	ackTimeout := 5 * time.Minute

	if err := h.Retry(ackTimeout, clk); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if h.Status != domain.HandoffStatusPending {
		t.Errorf("want pending after retry, got %q", h.Status)
	}
	if h.RetryCount != 1 {
		t.Errorf("want RetryCount 1, got %d", h.RetryCount)
	}
	wantDeadline := fixedNow.Add(ackTimeout)
	if !h.AckDeadline.Equal(wantDeadline) {
		t.Errorf("want AckDeadline %v, got %v", wantDeadline, h.AckDeadline)
	}

	// Retry from non-timeout → error
	err := h.Retry(ackTimeout, clk)
	if !errors.Is(err, domain.ErrInvalidHandoffTransition) {
		t.Errorf("retry from pending: want ErrInvalidHandoffTransition, got %v", err)
	}
}

func TestHandoff_IsTimedOut(t *testing.T) {
	h := newHandoff()
	// AckDeadline = fixedNow + 2min; now = fixedNow → not timed out
	if h.IsTimedOut(fixedNow) {
		t.Error("IsTimedOut: expected false before deadline")
	}
	// now = fixedNow + 3min → timed out
	if !h.IsTimedOut(fixedNow.Add(3 * time.Minute)) {
		t.Error("IsTimedOut: expected true after deadline")
	}
	// completed → never timed out regardless of deadline
	clk := domainClock{t: fixedNow}
	h2 := newHandoff()
	_ = h2.Acknowledge(clk)
	_ = h2.Complete(clk)
	if h2.IsTimedOut(fixedNow.Add(10 * time.Minute)) {
		t.Error("IsTimedOut: expected false for completed handoff")
	}
}
