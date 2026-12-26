package kbapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeReviewFreshness struct {
	missing []string
	err     error
}

func (f *fakeReviewFreshness) CheckFreshness(_ context.Context, _ string, _ time.Time) ([]string, error) {
	return f.missing, f.err
}

func cardWithStartedAt(id string, startedAt time.Time) kanban.Card {
	c := testCard(id)
	c.StartedAt = startedAt
	return c
}

func gateStatusByName(t *testing.T, gates *fakeGateRepo, cardID, name string) (kanban.Gate, bool) {
	t.Helper()
	list, err := gates.ListGatesByPhase(context.Background(), cardID, "review")
	if err != nil {
		t.Fatalf("ListGatesByPhase: %v", err)
	}
	for _, g := range list {
		if g.Name == name {
			return g, true
		}
	}
	return kanban.Gate{}, false
}

func TestReviewFreshness_NilPort_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	c := cardWithStartedAt("CD-1", time.Now())
	if err := svc.checkReviewFreshnessGate(context.Background(), c); err != nil {
		t.Errorf("nil port should not block: %v", err)
	}
}

func TestReviewFreshness_ZeroStartedAt_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: []string{"domainmap-analyze"}}
	if err := svc.checkReviewFreshnessGate(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("zero StartedAt should not block: %v", err)
	}
}

func TestReviewFreshness_AllFresh_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: nil}
	c := cardWithStartedAt("CD-1", time.Now())
	if err := svc.checkReviewFreshnessGate(context.Background(), c); err != nil {
		t.Errorf("all fresh should not block: %v", err)
	}
}

func TestReviewFreshness_StaleArtifacts_Blocks(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: []string{"domainmap-analyze", "rag-index"}}
	c := cardWithStartedAt("CD-1", time.Now())
	err := svc.checkReviewFreshnessGate(context.Background(), c)
	if !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Errorf("stale artifacts: got %v, want ErrReviewGateStale", err)
	}
}

func TestReviewFreshness_AdapterError_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{err: errors.New("jobs offline")}
	c := cardWithStartedAt("CD-1", time.Now())
	if err := svc.checkReviewFreshnessGate(context.Background(), c); err != nil {
		t.Errorf("adapter error should not block: %v", err)
	}
}

func TestReviewFreshness_OneStale_Blocks(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: []string{"rag-index"}}
	c := cardWithStartedAt("CD-1", time.Now())
	err := svc.checkReviewFreshnessGate(context.Background(), c)
	if !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Errorf("one stale artifact: got %v, want ErrReviewGateStale", err)
	}
}

func TestCheckReviewFreshnessGate_AutoResolvesAfterRefresh(t *testing.T) {
	ctx := context.Background()
	gates := newFakeGateRepo()
	fresh := &fakeReviewFreshness{missing: []string{"domainmap-analyze"}}
	svc := NewCardService(CardPorts{Gates: gates, ReviewFreshness: fresh}, newClock(), "ukar")
	card := kanban.Card{ID: "CD-FR-1", StartedAt: time.Now().Add(-time.Minute)}

	// Seed an unrelated review gate to confirm auto-resolution leaves it untouched.
	manual, _ := kanban.NewGate(card.ID, "review", "independent-judge", "manual review", true, nil)
	_ = gates.SaveGate(ctx, manual)

	if err := svc.checkReviewFreshnessGate(ctx, card); !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Fatalf("want ErrReviewGateStale, got %v", err)
	}
	g, ok := gateStatusByName(t, gates, card.ID, "review-stale:domainmap-analyze")
	if !ok || g.Status != kanban.GatePending {
		t.Fatalf("want pending gate, got ok=%v gate=%+v", ok, g)
	}

	fresh.missing = nil
	if err := svc.checkReviewFreshnessGate(ctx, card); err != nil {
		t.Fatalf("expected nil after refresh, got %v", err)
	}
	g, ok = gateStatusByName(t, gates, card.ID, "review-stale:domainmap-analyze")
	if !ok || g.Status != kanban.GatePassed || g.ResolvedAt.IsZero() || g.MetAt == nil {
		t.Fatalf("want auto-passed gate, got ok=%v gate=%+v", ok, g)
	}
	other, okOther := gateStatusByName(t, gates, card.ID, "independent-judge")
	if !okOther || other.Status != kanban.GatePending {
		t.Fatalf("unrelated review gate must stay pending, got ok=%v gate=%+v", okOther, other)
	}
}

func TestCheckReviewFreshnessGate_PartialRefresh(t *testing.T) {
	ctx := context.Background()
	gates := newFakeGateRepo()
	fresh := &fakeReviewFreshness{missing: []string{"domainmap-analyze", "rag-index"}}
	svc := NewCardService(CardPorts{Gates: gates, ReviewFreshness: fresh}, newClock(), "ukar")
	card := kanban.Card{ID: "CD-FR-2", StartedAt: time.Now().Add(-time.Minute)}

	if err := svc.checkReviewFreshnessGate(ctx, card); !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Fatalf("want ErrReviewGateStale, got %v", err)
	}

	// Only domainmap-analyze is refreshed; rag-index stays stale.
	fresh.missing = []string{"rag-index"}
	if err := svc.checkReviewFreshnessGate(ctx, card); !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Fatalf("want ErrReviewGateStale on partial refresh, got %v", err)
	}
	dm, okDM := gateStatusByName(t, gates, card.ID, "review-stale:domainmap-analyze")
	rag, okRAG := gateStatusByName(t, gates, card.ID, "review-stale:rag-index")
	if !okDM || dm.Status != kanban.GatePassed {
		t.Fatalf("expected domainmap-analyze auto-passed, got ok=%v gate=%+v", okDM, dm)
	}
	if !okRAG || rag.Status != kanban.GatePending {
		t.Fatalf("expected rag-index still pending, got ok=%v gate=%+v", okRAG, rag)
	}
}
