package contextownership_test

import (
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/contextownership"
)

func TestClaim_Fresh_Succeeds(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()
	rec, err := svc.Claim(contextownership.ClaimRequest{
		WorkspaceID: "ws-a",
		ContextID:   "ctx-1",
		AgentName:   "agent-alpha",
	})
	if err != nil {
		t.Fatalf("fresh claim: unexpected error: %v", err)
	}
	if rec.WorkspaceID != "ws-a" || rec.ContextID != "ctx-1" || rec.AgentName != "agent-alpha" {
		t.Errorf("fresh claim record mismatch: %+v", rec)
	}
}

func TestClaim_SameAgent_Reentrant(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()
	req := contextownership.ClaimRequest{WorkspaceID: "ws-a", ContextID: "ctx-1", AgentName: "agent-alpha"}
	svc.Claim(req)
	_, err := svc.Claim(req)
	if err != nil {
		t.Errorf("same-agent re-claim: want nil error, got %v", err)
	}
}

func TestClaim_CrossAgent_RejectsRegardlessOfForce(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()
	svc.Claim(contextownership.ClaimRequest{WorkspaceID: "ws-a", ContextID: "ctx-1", AgentName: "agent-alpha"})

	for _, force := range []bool{false, true} {
		_, err := svc.Claim(contextownership.ClaimRequest{
			WorkspaceID: "ws-a",
			ContextID:   "ctx-1",
			AgentName:   "agent-beta",
			Force:       force,
		})
		var conflictErr *contextownership.OwnershipConflictError
		if !errors.As(err, &conflictErr) {
			t.Errorf("force=%v: want OwnershipConflictError, got %v", force, err)
		}
	}
}

// TestIsolation_SameContextIDTwoDifferentWorkspaces verifies that claiming the
// same ContextID in two different workspaces never conflicts (invariant 4).
func TestIsolation_SameContextIDTwoDifferentWorkspaces(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()

	recA, err := svc.Claim(contextownership.ClaimRequest{
		WorkspaceID: "ws-a",
		ContextID:   "shared",
		AgentName:   "agent-a",
	})
	if err != nil {
		t.Fatalf("claim ws-a: %v", err)
	}

	// Different agent claiming the same context-id in ws-b — must succeed (isolated).
	recB, err := svc.Claim(contextownership.ClaimRequest{
		WorkspaceID: "ws-b",
		ContextID:   "shared",
		AgentName:   "agent-b",
	})
	if err != nil {
		t.Fatalf("claim ws-b different agent same ctx: %v (isolation breach)", err)
	}

	if recA.WorkspaceID != "ws-a" || recB.WorkspaceID != "ws-b" {
		t.Errorf("workspace_id not preserved: A=%s B=%s", recA.WorkspaceID, recB.WorkspaceID)
	}
}

// TestIsolation_ListFiltered verifies List only returns records for the given workspace (invariant 2).
func TestIsolation_ListFiltered(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()

	svc.Claim(contextownership.ClaimRequest{WorkspaceID: "ws-a", ContextID: "ctx-a", AgentName: "agent-a"})
	svc.Claim(contextownership.ClaimRequest{WorkspaceID: "ws-b", ContextID: "ctx-b", AgentName: "agent-b"})
	svc.Claim(contextownership.ClaimRequest{WorkspaceID: "ws-a", ContextID: "ctx-a2", AgentName: "agent-a"})

	listA := svc.List("ws-a")
	if len(listA) != 2 {
		t.Errorf("List(ws-a): want 2, got %d", len(listA))
	}
	for _, r := range listA {
		if r.WorkspaceID != "ws-a" {
			t.Errorf("List(ws-a) returned record from workspace %s", r.WorkspaceID)
		}
	}

	listB := svc.List("ws-b")
	if len(listB) != 1 {
		t.Errorf("List(ws-b): want 1, got %d", len(listB))
	}
}

// TestIsolation_ReleaseRequiresWorkspaceMatch verifies Release only removes when
// both agent and workspace match (invariant 3).
func TestIsolation_ReleaseRequiresWorkspaceMatch(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()
	svc.Claim(contextownership.ClaimRequest{WorkspaceID: "ws-b", ContextID: "ctx-z", AgentName: "agent-a"})

	// Release from ws-a — different workspace — must be a no-op (not found).
	released, err := svc.Release("ws-a", "ctx-z", "agent-a")
	if err != nil {
		t.Errorf("cross-ws release: unexpected error %v", err)
	}
	if released {
		t.Errorf("cross-ws release: want released=false, got true")
	}

	// ctx-z must still exist in ws-b.
	recs := svc.List("ws-b")
	if len(recs) != 1 || recs[0].ContextID != "ctx-z" {
		t.Errorf("ctx-z must still exist in ws-b after cross-workspace release attempt")
	}

	// Correct workspace + correct agent — must succeed.
	released2, err := svc.Release("ws-b", "ctx-z", "agent-a")
	if err != nil || !released2 {
		t.Errorf("valid release: want (true, nil), got (%v, %v)", released2, err)
	}
}

// TestIsolation_ReleaseWrongAgent_ConflictError verifies Release returns
// OwnershipConflictError when the agent does not own the context (invariant 3).
func TestIsolation_ReleaseWrongAgent_ConflictError(t *testing.T) {
	svc := contextownership.NewContextOwnershipService()
	svc.Claim(contextownership.ClaimRequest{WorkspaceID: "ws-a", ContextID: "ctx-owned", AgentName: "agent-a"})

	_, err := svc.Release("ws-a", "ctx-owned", "agent-b")
	var conflictErr *contextownership.OwnershipConflictError
	if !errors.As(err, &conflictErr) {
		t.Errorf("wrong-agent release: want OwnershipConflictError, got %v", err)
	}
}
