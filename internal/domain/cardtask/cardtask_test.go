// Unit tests for the CardTask FSM's discarded terminal state
// (CD-CARDTASK-DISCARDED-STATE).
package cardtask

import (
	"errors"
	"testing"
	"time"
)

func newTestTask(t *testing.T, status TaskStatus) CardTask {
	t.Helper()
	ct, err := NewCardTask("CT-TEST-1", TaskContract{
		TaskID: "CT-TEST-1", CardID: "CD-TEST", CardSummary: "s",
		Unit: Unit{Type: UnitClass, Name: "Foo"},
	}, time.Now())
	if err != nil {
		t.Fatalf("NewCardTask: %v", err)
	}
	ct.Status = status
	return ct
}

func TestDiscard_RequiresNonEmptyReason(t *testing.T) {
	ct := newTestTask(t, StatusDraft)
	if err := ct.Discard("", time.Now()); !errors.Is(err, ErrEmptyDiscardReason) {
		t.Fatalf("Discard with empty reason = %v, want ErrEmptyDiscardReason", err)
	}
	if ct.Status != StatusDraft {
		t.Errorf("status must stay unchanged on a rejected discard, got %q", ct.Status)
	}
}

func TestDiscard_AllowedFromDraftReadyDoing(t *testing.T) {
	for _, from := range []TaskStatus{StatusDraft, StatusReady, StatusDoing} {
		t.Run(string(from), func(t *testing.T) {
			ct := newTestTask(t, from)
			now := time.Now()
			if err := ct.Discard("superseded by CD-999", now); err != nil {
				t.Fatalf("Discard from %s: %v", from, err)
			}
			if ct.Status != StatusDiscarded {
				t.Errorf("status = %q, want discarded", ct.Status)
			}
			if ct.DiscardedReason != "superseded by CD-999" {
				t.Errorf("DiscardedReason = %q, want the given reason", ct.DiscardedReason)
			}
			if !ct.DiscardedAt.Equal(now) {
				t.Errorf("DiscardedAt = %v, want %v", ct.DiscardedAt, now)
			}
		})
	}
}

func TestDiscard_RejectedFromValidatedAndIntegrated(t *testing.T) {
	for _, from := range []TaskStatus{StatusValidated, StatusIntegrated} {
		t.Run(string(from), func(t *testing.T) {
			ct := newTestTask(t, from)
			if err := ct.Discard("too late", time.Now()); !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("Discard from %s = %v, want ErrInvalidTransition", from, err)
			}
			if ct.Status != from {
				t.Errorf("status must stay %q on a rejected discard, got %q", from, ct.Status)
			}
		})
	}
}

func TestDiscard_IsTerminal(t *testing.T) {
	if !IsTerminal(StatusDiscarded) {
		t.Error("StatusDiscarded must be terminal (no outgoing transitions)")
	}
	if CanTransition(StatusDiscarded, StatusDraft) {
		t.Error("discarded must not transition back to draft or anywhere else")
	}
}

// Transition (the non-discard path) must reject StatusDiscarded as a target —
// callers must go through Discard, which enforces the mandatory reason.
func TestTransition_RejectsDiscardedWithoutReason(t *testing.T) {
	ct := newTestTask(t, StatusDraft)
	if err := ct.Transition(StatusDiscarded); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("Transition(StatusDiscarded) = %v, want ErrInvalidTransition — must go through Discard instead", err)
	}
	if ct.Status != StatusDraft {
		t.Errorf("status must stay unchanged, got %q", ct.Status)
	}
}
