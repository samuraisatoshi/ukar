package context_test

import (
	"testing"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

func TestNewSession_PlanningState(t *testing.T) {
	sess, err := ctxdomain.NewSession("WORKSPACE", "do something", "agent1", ctxdomain.SessionTypeCardWork, "default")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sess.State != ctxdomain.SessionStatePlanning {
		t.Errorf("expected planning, got %q", sess.State)
	}
	if sess.WorkspaceID != "WORKSPACE" {
		t.Errorf("unexpected workspaceID %q", sess.WorkspaceID)
	}
	if sess.ID == "" {
		t.Error("expected non-empty ID")
	}
}

func TestBeginWork_TransitionsToWip(t *testing.T) {
	sess, _ := ctxdomain.NewSession("WORKSPACE", "purpose", "", ctxdomain.SessionTypeCardWork, "default")
	if err := sess.BeginWork(); err != nil {
		t.Fatalf("BeginWork failed: %v", err)
	}
	if sess.State != ctxdomain.SessionStateWip {
		t.Errorf("expected wip, got %q", sess.State)
	}
}

func TestFinish_TransitionsToCompleted(t *testing.T) {
	sess, _ := ctxdomain.NewSession("WORKSPACE", "purpose", "", ctxdomain.SessionTypeCardWork, "default")
	_ = sess.BeginWork()
	if err := sess.Finish("all done"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if sess.State != ctxdomain.SessionStateCompleted {
		t.Errorf("expected completed, got %q", sess.State)
	}
	if sess.Summary != "all done" {
		t.Errorf("unexpected summary %q", sess.Summary)
	}
	if sess.FinishedAt == nil {
		t.Error("expected finishedAt to be set")
	}
}

// TestFinish_FromPlanning_TransitionsToCompleted: CD-CONTEXT-SESSION-FINISH-
// FSM-GAP. A session that never had BeginWork() called (the real production
// path — nothing calls it) must still be closable via Finish().
func TestFinish_FromPlanning_TransitionsToCompleted(t *testing.T) {
	sess, _ := ctxdomain.NewSession("WORKSPACE", "purpose", "", ctxdomain.SessionTypeCardWork, "default")
	if sess.State != ctxdomain.SessionStatePlanning {
		t.Fatalf("test setup: expected planning, got %q", sess.State)
	}
	if err := sess.Finish("closed without ever reaching wip"); err != nil {
		t.Fatalf("Finish from planning failed: %v", err)
	}
	if sess.State != ctxdomain.SessionStateCompleted {
		t.Errorf("expected completed, got %q", sess.State)
	}
	if sess.Summary != "closed without ever reaching wip" {
		t.Errorf("unexpected summary %q", sess.Summary)
	}
	if sess.FinishedAt == nil {
		t.Error("expected finishedAt to be set")
	}
}

func TestCancel_FromPlanning(t *testing.T) {
	sess, _ := ctxdomain.NewSession("WORKSPACE", "purpose", "", ctxdomain.SessionTypeCardWork, "default")
	if err := sess.Cancel(); err != nil {
		t.Fatalf("Cancel from planning failed: %v", err)
	}
	if sess.State != ctxdomain.SessionStateCancelled {
		t.Errorf("expected cancelled, got %q", sess.State)
	}
}

func TestCancel_FromWip(t *testing.T) {
	sess, _ := ctxdomain.NewSession("WORKSPACE", "purpose", "", ctxdomain.SessionTypeCardWork, "default")
	_ = sess.BeginWork()
	if err := sess.Cancel(); err != nil {
		t.Fatalf("Cancel from wip failed: %v", err)
	}
	if sess.State != ctxdomain.SessionStateCancelled {
		t.Errorf("expected cancelled, got %q", sess.State)
	}
}

func TestInvalidTransition_CompletedToWip(t *testing.T) {
	sess, _ := ctxdomain.NewSession("WORKSPACE", "purpose", "", ctxdomain.SessionTypeCardWork, "default")
	_ = sess.BeginWork()
	_ = sess.Finish("")
	err := sess.BeginWork()
	if err == nil {
		t.Fatal("expected error on completed→wip transition, got nil")
	}
}

func TestNewSession_EmptyPurposeErrors(t *testing.T) {
	_, err := ctxdomain.NewSession("WORKSPACE", "  ", "", ctxdomain.SessionTypeCardWork, "default")
	if err == nil {
		t.Fatal("expected error for empty purpose")
	}
}

func TestNewCheckpoint_IDFormat(t *testing.T) {
	cp, err := ctxdomain.NewCheckpoint("SESSION-ID", 3, "some content", "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "SESSION-ID--cp-3"
	if cp.ID != want {
		t.Errorf("expected ID %q, got %q", want, cp.ID)
	}
}
