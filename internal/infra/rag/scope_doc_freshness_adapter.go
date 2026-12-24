package rag

import (
	"context"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
)

// ScopeDocFreshnessAdapter implements kbapp.ScopeDocFreshnessPort. It searches
// the vault namespace for a scope doc tagged with the given card_id and checks
// whether its metadata["status"] is "implemented".
type ScopeDocFreshnessAdapter struct {
	svc *ragapp.Service
}

// NewScopeDocFreshnessAdapter wraps the RAG service as a freshness checker.
func NewScopeDocFreshnessAdapter(svc *ragapp.Service) *ScopeDocFreshnessAdapter {
	return &ScopeDocFreshnessAdapter{svc: svc}
}

// CheckFreshness searches vault/workspaceID for chunks tagged card_id=cardID.
// Returns (true, source, nil) if found with status=="implemented",
// (false, source, nil) if found but not implemented, ("", "", nil) if not found.
func (a *ScopeDocFreshnessAdapter) CheckFreshness(ctx context.Context, cardID, workspaceID string) (bool, string, error) {
	if a == nil || a.svc == nil {
		return false, "", nil
	}
	query := "scope doc " + cardID
	hits, err := a.svc.SearchVault(ctx, workspaceID, query, 5)
	if err != nil {
		return false, "", err
	}
	for _, r := range hits {
		meta := r.Chunk.Metadata
		if meta[vaultMetaCardID] != cardID {
			continue
		}
		source := meta[vaultMetaSource]
		if source == "" {
			source = meta["title"]
		}
		return meta["status"] == "implemented", source, nil
	}
	return false, "", nil
}

// Ensure compile-time interface satisfaction.
var _ kbapp.ScopeDocFreshnessPort = (*ScopeDocFreshnessAdapter)(nil)
