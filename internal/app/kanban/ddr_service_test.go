package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type memDDRRepo struct {
	items  map[string]kanban.DDR
	policy map[string]kanban.ReviewPolicy
}

func newMemDDRRepo() *memDDRRepo {
	return &memDDRRepo{items: map[string]kanban.DDR{}, policy: map[string]kanban.ReviewPolicy{}}
}

func (m *memDDRRepo) key(ws, id string) string { return ws + "::" + id }

func (m *memDDRRepo) Save(_ context.Context, d kanban.DDR) error {
	m.items[m.key(d.WorkspaceID, d.ID)] = d
	return nil
}

func (m *memDDRRepo) Get(_ context.Context, id, ws string) (kanban.DDR, error) {
	d, ok := m.items[m.key(ws, id)]
	if !ok {
		return kanban.DDR{}, kanban.ErrNotFound
	}
	return d, nil
}

func (m *memDDRRepo) List(_ context.Context, ws string) ([]kanban.DDR, error) {
	var out []kanban.DDR
	for _, d := range m.items {
		if d.WorkspaceID == ws {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memDDRRepo) ListByCard(_ context.Context, ws, cardID string) ([]kanban.DDR, error) {
	var out []kanban.DDR
	for _, d := range m.items {
		if d.WorkspaceID == ws && d.CardID == cardID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memDDRRepo) GetPolicy(_ context.Context, ws string) (kanban.ReviewPolicy, bool, error) {
	p, ok := m.policy[ws]
	return p, ok, nil
}

func (m *memDDRRepo) SavePolicy(_ context.Context, p kanban.ReviewPolicy) error {
	m.policy[p.WorkspaceID] = p
	return nil
}

func TestDDRService_LifecycleAndGuards(t *testing.T) {
	ctx := context.Background()
	repo := newMemDDRRepo()
	var finalized []string
	svc := NewDDRService(repo).WithPolicyRepo(repo).WithOnFinalized(func(_ context.Context, _ string, d kanban.DDR) {
		finalized = append(finalized, d.ID+":"+string(d.Status))
	})

	// 1. Local reversible auto-activates to live.
	autoDDR, err := svc.Record(ctx, kanban.DDR{
		ID: "DDR-1", WorkspaceID: "ws-a", CardID: "CD-1", Title: "Helper split", Decision: "Split helper", AuthorID: "bot-a",
	})
	if err != nil || autoDDR.Status != kanban.DDRStatusLive {
		t.Fatalf("expected auto DDR live, got %+v err=%v", autoDDR, err)
	}

	// 2. Same ID in another workspace does not collide.
	otherWS, err := svc.Record(ctx, kanban.DDR{
		ID: "DDR-1", WorkspaceID: "ws-b", Title: "Other WS", Decision: "Different decision", AuthorID: "bot-b",
	})
	if err != nil || otherWS.WorkspaceID != "ws-b" {
		t.Fatalf("workspace scoping failed: %+v err=%v", otherWS, err)
	}

	// 3. Forced override escalates to human_required even with local blast radius.
	forced, err := svc.Record(ctx, kanban.DDR{
		ID: "DDR-2", WorkspaceID: "ws-a", CardID: "CD-2", Title: "Forced choice", Decision: "Skip benchmark",
		AuthorID: "bot-a", ForcedOverride: true,
	})
	if err != nil || forced.Status != kanban.DDRStatusProposed || forced.RequiredReviewTier != kanban.DDRTierHumanRequired {
		t.Fatalf("expected proposed+human_required, got %+v err=%v", forced, err)
	}

	// 4. Author self-review blocked.
	if _, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-2", Action: "approve", ReviewerID: "bot-a", ReviewerKind: "human"}); !errors.Is(err, kanban.ErrDDRSelfReviewForbidden) {
		t.Fatalf("expected self-review forbidden, got %v", err)
	}

	// 5. Agent review blocked on human_required.
	if _, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-2", Action: "approve", ReviewerID: "bot-b", ReviewerKind: "agent"}); !errors.Is(err, kanban.ErrDDRHumanReviewRequired) {
		t.Fatalf("expected human review required, got %v", err)
	}

	// 6. Card gate blocks while DDR-2 is proposed.
	if issues, err := svc.CheckCardDecisions(ctx, "ws-a", "CD-2"); err != nil || len(issues) == 0 {
		t.Fatalf("expected card decision gate block, issues=%v err=%v", issues, err)
	}

	// 7. Human approves -> approved.
	approved, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-2", Action: "approve", ReviewerID: "human-1", ReviewerKind: "human"})
	if err != nil || approved.Status != kanban.DDRStatusApproved {
		t.Fatalf("expected approved, got %+v err=%v", approved, err)
	}

	// 8. TOCTOU edit after approval auto-reverts to proposed.
	reverted, err := svc.Record(ctx, kanban.DDR{
		ID: "DDR-2", WorkspaceID: "ws-a", CardID: "CD-2", Title: "Forced choice", Decision: "Edited after approval",
		AuthorID: "bot-a", ForcedOverride: true,
	})
	if err != nil || reverted.Status != kanban.DDRStatusProposed || reverted.ReviewedContentHash != "" {
		t.Fatalf("expected auto-revert to proposed, got %+v err=%v", reverted, err)
	}

	// 9. Re-approve, activate, then supersede by DDR-1.
	if _, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-2", Action: "approve", ReviewerID: "human-1", ReviewerKind: "human"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-2", Action: "activate", ReviewerID: "human-1", ReviewerKind: "human"}); err != nil {
		t.Fatal(err)
	}
	if issues, err := svc.CheckCardDecisions(ctx, "ws-a", "CD-2"); err != nil || len(issues) != 0 {
		t.Fatalf("expected card gate clear once live, issues=%v err=%v", issues, err)
	}
	if _, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-2", Action: "supersede", SupersededBy: "DDR-1"}); err != nil {
		t.Fatal(err)
	}

	// 10. Direct tamper in store blocks activate.
	tampered := kanban.DDR{
		ID: "DDR-3", WorkspaceID: "ws-a", Title: "Tamper", Decision: "Orig", Status: kanban.DDRStatusApproved,
		RequiredReviewTier: kanban.DDRTierPeerAgent, ReviewedContentHash: "stale-hash",
	}
	_ = repo.Save(ctx, tampered)
	if _, err := svc.Review(ctx, ReviewDDRInput{WorkspaceID: "ws-a", ID: "DDR-3", Action: "activate"}); !errors.Is(err, kanban.ErrDDRContentTampered) {
		t.Fatalf("expected tampered error, got %v", err)
	}

	// 11. Policy mutation requires admin.
	if _, err := svc.SetPolicy(ctx, "ws-a", "bot-a", false, nil); !errors.Is(err, kanban.ErrDDRPolicyAdminOnly) {
		t.Fatalf("expected admin-only error, got %v", err)
	}
	if len(finalized) < 3 {
		t.Fatalf("expected finalized callbacks, got %v", finalized)
	}
}
