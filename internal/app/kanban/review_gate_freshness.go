package kbapp

import (
	"context"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ReviewFreshnessPort checks whether the workspace domainmap and RAG index
// were refreshed after a given reference time (typically card.StartedAt).
// See: vault://12-Scope-Docs/CD-887-review-gate-domainmap-rag-vault.md
type ReviewFreshnessPort interface {
	// CheckFreshness returns the names of stale artifacts (empty = all fresh).
	// A non-nil error is treated as non-blocking (port offline, skip gate).
	CheckFreshness(ctx context.Context, workspaceID string, since time.Time) (missing []string, err error)
}

// checkReviewFreshnessGate enforces review pre-conditions (a) domainmap and
// (b) RAG index must have run after card.StartedAt. Port nil or error → skip
// (backward-compatible; existing callers without the port are unaffected).
func (s *CardService) checkReviewFreshnessGate(ctx context.Context, c kanban.Card) error {
	if s.ports.ReviewFreshness == nil || c.StartedAt.IsZero() {
		return nil
	}
	missing, err := s.ports.ReviewFreshness.CheckFreshness(ctx, s.workspace, c.StartedAt)
	if err != nil {
		return nil
	}
	_ = resolveFreshReviewGates(ctx, s.ports.Gates, c.ID, missing)
	if len(missing) == 0 {
		return nil
	}
	_ = persistReviewGates(ctx, s.ports.Gates, c.ID, missing)
	return kanban.ErrReviewGateStale
}

// resolveFreshReviewGates auto-passes any pending review-stale:* gates whose
// artifact is no longer reported stale by CheckFreshness.
func resolveFreshReviewGates(ctx context.Context, gates kanban.GateRepo, cardID string, stillMissing []string) error {
	if gates == nil {
		return nil
	}
	staleSet := make(map[string]bool, len(stillMissing))
	for _, name := range stillMissing {
		staleSet["review-stale:"+strings.ReplaceAll(name, " ", "-")] = true
	}
	list, err := gates.ListGatesByPhase(ctx, cardID, "review")
	if err != nil {
		return err
	}
	now := time.Now()
	for _, g := range list {
		if !strings.HasPrefix(g.Name, "review-stale:") || g.Status != kanban.GatePending || staleSet[g.Name] {
			continue
		}
		g.Status = kanban.GatePassed
		g.Evidence = "auto-resolved: artifact refreshed after card start"
		g.ResolvedAt = now
		g.MetAt = &now
		_ = gates.SaveGate(ctx, g)
	}
	return nil
}

// persistReviewGates saves one blocking gate per stale artifact so next-step
// and board-view surface them as pending gates. Best-effort: gate save failures
// are silently dropped — the primary error (ErrReviewGateStale) is still raised.
func persistReviewGates(ctx context.Context, gates kanban.GateRepo, cardID string, missing []string) error {
	for _, name := range missing {
		desc := "run " + name + " after your last commit before moving to review"
		g, err := kanban.NewGate(cardID, "review", "review-stale:"+strings.ReplaceAll(name, " ", "-"), desc, true, nil)
		if err != nil {
			continue
		}
		_ = gates.SaveGate(ctx, g)
	}
	return nil
}
