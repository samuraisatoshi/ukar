package runbookforgeapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
)

type fakeRegistrar struct {
	calls int
	last  runbook.Runbook
}

func (f *fakeRegistrar) Register(_ context.Context, r runbook.Runbook) (runbook.Runbook, error) {
	f.calls++
	f.last = r
	if r.ID == "" {
		r.ID = "rb-generated"
	}
	return r, nil
}

func seedCandidate(t *testing.T, store *fakeCandStore, reuse int) runbookforge.RunbookCandidate {
	t.Helper()
	c, err := runbookforge.NewRunbookCandidate("WS", "probe LAN", "python3 scan <ADDR>", "python3 scan <ADDR>", reuse, []string{"o1", "o2"})
	if err != nil {
		t.Fatalf("NewRunbookCandidate: %v", err)
	}
	if err := store.CreateCandidate(context.Background(), c); err != nil {
		t.Fatalf("CreateCandidate: %v", err)
	}
	return c
}

func TestPromote_RequiresHumanConfirmation(t *testing.T) {
	store := newFakeCandStore()
	reg := &fakeRegistrar{}
	svc := NewPromotionService(store, reg)
	c := seedCandidate(t, store, 2)

	_, err := svc.Promote(context.Background(), "WS", c.ID, false)
	if !errors.Is(err, ErrPromotionRequiresHumanConfirmation) {
		t.Fatalf("err = %v, want ErrPromotionRequiresHumanConfirmation", err)
	}
	if reg.calls != 0 {
		t.Errorf("registrar must NOT be called without human confirmation, got %d calls", reg.calls)
	}
}

func TestPromote_NotReady(t *testing.T) {
	store := newFakeCandStore()
	reg := &fakeRegistrar{}
	svc := NewPromotionService(store, reg)
	c := seedCandidate(t, store, 1) // reuse 1 => not ready

	_, err := svc.Promote(context.Background(), "WS", c.ID, true)
	if !errors.Is(err, runbookforge.ErrCandidateNotReady) {
		t.Fatalf("err = %v, want ErrCandidateNotReady", err)
	}
	if reg.calls != 0 {
		t.Errorf("registrar must NOT be called for a not-ready candidate, got %d calls", reg.calls)
	}
}

func TestPromote_HappyPath(t *testing.T) {
	store := newFakeCandStore()
	reg := &fakeRegistrar{}
	svc := NewPromotionService(store, reg)
	c := seedCandidate(t, store, 2)

	promoted, err := svc.Promote(context.Background(), "WS", c.ID, true)
	if err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if reg.calls != 1 {
		t.Fatalf("registrar must be called exactly once, got %d", reg.calls)
	}
	if reg.last.Type != runbook.TypeWorkspaceReusable {
		t.Errorf("registered runbook type = %q, want workspace-reusable", reg.last.Type)
	}
	if len(reg.last.Steps) != 1 || reg.last.Steps[0].Command != c.OpSkeleton {
		t.Errorf("registered runbook must carry the op skeleton as its single step")
	}
	if reg.last.Steps[0].Target != runbook.TargetLocal {
		t.Errorf("captured op must run under the human's local shell authority")
	}
	if promoted.Status != runbookforge.CandidatePromoted || promoted.PromotedRunbookID == "" {
		t.Errorf("candidate must be promoted with a runbook id, got status=%q id=%q", promoted.Status, promoted.PromotedRunbookID)
	}
	// Persisted.
	got, _ := store.GetCandidate(context.Background(), "WS", c.ID)
	if got.Status != runbookforge.CandidatePromoted {
		t.Errorf("promotion must be persisted, got status %q", got.Status)
	}
}

func TestReject(t *testing.T) {
	store := newFakeCandStore()
	reg := &fakeRegistrar{}
	svc := NewPromotionService(store, reg)
	c := seedCandidate(t, store, 2)

	rejected, err := svc.Reject(context.Background(), "WS", c.ID)
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if rejected.Status != runbookforge.CandidateRejected {
		t.Errorf("status = %q, want rejected", rejected.Status)
	}
	if reg.calls != 0 {
		t.Errorf("reject must never call the registrar, got %d", reg.calls)
	}
}

type fakeIndexer struct {
	calls       int
	lastSkel    string
	lastRunbook string
}

func (f *fakeIndexer) Index(_ context.Context, _, runbookID, _, skeleton string) error {
	f.calls++
	f.lastRunbook = runbookID
	f.lastSkel = skeleton
	return nil
}

func TestPromote_IndexesOnSuccess(t *testing.T) {
	store := newFakeCandStore()
	reg := &fakeRegistrar{}
	idx := &fakeIndexer{}
	svc := NewPromotionService(store, reg)
	svc.SetIndexer(idx)
	c := seedCandidate(t, store, 2)

	if _, err := svc.Promote(context.Background(), "WS", c.ID, true); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if idx.calls != 1 {
		t.Fatalf("promotion must index the runbook exactly once, got %d", idx.calls)
	}
	if idx.lastSkel != c.OpSkeleton {
		t.Errorf("indexed skeleton = %q, want %q", idx.lastSkel, c.OpSkeleton)
	}
	if idx.lastRunbook == "" {
		t.Errorf("indexed runbook id must be the registered id, got empty")
	}
}
