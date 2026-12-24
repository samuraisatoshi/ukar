package agentregistry_test

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// TestSaveConditional_StaleExpectedUpdatedAtRejected covers the optimistic-
// lock guard at the repo contract level (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS):
// UpdateAgent/ActivateAgent/DeactivateAgent all read `existing` immediately
// before writing, so a fake with no artificial delay can never observe a
// stale read through the service methods themselves — the race window only
// exists against the real concurrent Postgres backend. What every caller
// actually depends on is SaveConditional's own contract: a write whose
// expectedUpdatedAt no longer matches what's persisted (because another
// writer already landed) must be rejected (false, nil), not silently
// overwrite the concurrent change.
func TestSaveConditional_StaleExpectedUpdatedAtRejected(t *testing.T) {
	_, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("concurrent-agent")
	p.Status = domain.StatusActive
	p.UpdatedAt = testClock.Now()
	profiles.store[p.ID] = p
	staleExpected := p.UpdatedAt

	// Another writer lands first, moving UpdatedAt forward.
	concurrent := p
	concurrent.SystemPrompt = "written by the other request"
	concurrent.UpdatedAt = testClock.Now().Add(time.Second)
	profiles.store[p.ID] = concurrent

	// This caller's write is based on the now-stale UpdatedAt it read before
	// the concurrent write landed.
	stale := concurrent
	stale.SystemPrompt = "written by the stale request"
	ok, err := profiles.SaveConditional(ctx, stale, staleExpected)
	if err != nil {
		t.Fatalf("SaveConditional: %v", err)
	}
	if ok {
		t.Fatal("SaveConditional = true, want false (expectedUpdatedAt is stale)")
	}

	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.SystemPrompt != "written by the other request" {
		t.Errorf("SystemPrompt = %q, want the concurrent writer's value preserved (lost-update must be rejected, not silently overwritten)", stored.SystemPrompt)
	}
}

// TestUpdateAgent_WrapsSaveConditionalRejection covers the app-layer wiring:
// when the repo reports a CAS failure, UpdateAgent must surface
// ErrConcurrentUpdate to the caller rather than silently succeeding or
// returning a generic error.
func TestUpdateAgent_WrapsSaveConditionalRejection(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("wrap-concurrent-agent")
	p.Status = domain.StatusActive
	profiles.store[p.ID] = p
	profiles.rejectNextSaveConditional = true

	err := svc.UpdateAgent(ctx, domain.AgentProfile{ID: p.ID, SystemPrompt: "x"})
	if !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("error = %v, want ErrConcurrentUpdate", err)
	}
}

// TestActivateAgent_WrapsSaveConditionalRejection mirrors
// TestUpdateAgent_WrapsSaveConditionalRejection for the Activate flow — CAS
// rejection must surface as ErrConcurrentUpdate here too, not just on
// UpdateAgent (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS review finding).
func TestActivateAgent_WrapsSaveConditionalRejection(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("activate-concurrent")
	profiles.store[p.ID] = p
	profiles.rejectNextSaveConditional = true

	err := svc.ActivateAgent(ctx, p.ID)
	if !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("error = %v, want ErrConcurrentUpdate", err)
	}
}

// TestDeactivateAgent_WrapsSaveConditionalRejection mirrors
// TestUpdateAgent_WrapsSaveConditionalRejection for the Deactivate flow
// (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS review finding).
func TestDeactivateAgent_WrapsSaveConditionalRejection(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("deactivate-concurrent")
	p.Status = domain.StatusActive
	profiles.store[p.ID] = p
	profiles.rejectNextSaveConditional = true

	err := svc.DeactivateAgent(ctx, p.ID)
	if !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("error = %v, want ErrConcurrentUpdate", err)
	}
}
