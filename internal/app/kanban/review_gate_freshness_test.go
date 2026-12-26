package kbapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type stubReviewFreshness struct {
	missing []string
	err     error
}

func (s *stubReviewFreshness) CheckFreshness(_ context.Context, _ string, _ time.Time) ([]string, error) {
	return s.missing, s.err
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

func TestCheckReviewFreshnessGate_AutoResolvesAfterRefresh(t *testing.T) {
	ctx := context.Background()
	gates := newFakeGateRepo()
	fresh := &stubReviewFreshness{missing: []string{"domainmap-analyze"}}
	svc := NewCardService(CardPorts{Gates: gates, ReviewFreshness: fresh}, newClock(), "ukar")
	card := kanban.Card{ID: "CD-FR-1", StartedAt: time.Now().Add(-time.Minute)}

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
}

func TestCheckReviewFreshnessGate_PartialRefresh(t *testing.T) {
	ctx := context.Background()
	gates := newFakeGateRepo()
	fresh := &stubReviewFreshness{missing: []string{"domainmap-analyze", "rag-index"}}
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
