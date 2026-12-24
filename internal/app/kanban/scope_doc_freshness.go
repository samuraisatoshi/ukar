package kbapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ScopeDocFreshnessPort searches the vault RAG for a card's scope doc and
// checks whether it reflects the implemented state.
type ScopeDocFreshnessPort interface {
	// CheckFreshness returns (fresh, source, err):
	//   fresh=true  → doc exists with metadata["status"]=="implemented"
	//   fresh=false → doc exists but not yet marked implemented
	//   source=""   → no doc found in vault (skip gate, advisory only)
	CheckFreshness(ctx context.Context, cardID, workspaceID string) (fresh bool, source string, err error)
}

// checkScopeDocFreshness is called from checkDoneGate. When the vault contains
// a scope doc for the card but it is not marked as implemented, a blocking
// "scope-doc-stale" gate is persisted and ErrScopeDocStale is returned.
// Missing doc or port-nil → skip (non-blocking, backward-compatible).
func (s *CardService) checkScopeDocFreshness(ctx context.Context, c kanban.Card) error {
	if s.ports.ScopeDocFreshness == nil {
		return nil
	}
	fresh, source, err := s.ports.ScopeDocFreshness.CheckFreshness(ctx, c.ID, s.workspace)
	if err != nil || source == "" {
		return nil // non-blocking: vault offline or no scope doc
	}
	if fresh {
		return nil
	}
	msg := fmt.Sprintf("scope-doc-stale: %s — update ## Status to 'status: implemented' before closing", source)
	if g, gerr := kanban.NewGate(c.ID, "done", "scope-doc-stale", msg, true, nil); gerr == nil {
		_ = s.ports.Gates.SaveGate(ctx, g)
	}
	return kanban.ErrScopeDocStale
}
