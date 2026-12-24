// Package rag — vault_rag_adapter.go bridges the kanban application layer to
// the global RAG store for vault-sourced knowledge. Vault documents are indexed
// in workspace_id = "" (global) by scripts/vault-index/main.go, each chunk
// carrying metadata["namespace"] = "vault" plus domain/title/card_id/epic_id/
// source keys. This adapter reuses ragapp.Service.Search (global scope) and
// projects the matching chunks onto kbapp.VaultHit.
package rag

import (
	"context"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
)

// metadata keys written into each vault chunk by the vault indexer.
const (
	vaultMetaNamespace = "namespace"
	vaultMetaDomain    = "domain"
	vaultMetaTitle     = "title"
	vaultMetaCardID    = "card_id"
	vaultMetaEpicID    = "epic_id"
	vaultMetaSource    = "source"
)

// VaultRAGAdapter implements kbapp.VaultRAGPort using the vault namespace of the
// given workspace. Vault documents are stored in workspace_id=workspaceID,
// namespace="vault" via the /tools/rag.vault-index endpoint (CD-852/CD-853).
type VaultRAGAdapter struct {
	svc         *ragapp.Service
	workspaceID string
}

// NewVaultRAGAdapter constructs a VaultRAGAdapter scoped to workspaceID.
// A nil service yields an adapter whose Search returns (nil, nil) — callers that
// run without a configured RAG store degrade gracefully rather than panic.
func NewVaultRAGAdapter(svc *ragapp.Service, workspaceID string) *VaultRAGAdapter {
	return &VaultRAGAdapter{svc: svc, workspaceID: workspaceID}
}

// Search returns the top-k results from the global RAG whose metadata namespace
// == "vault" and, when domain is non-empty, domain == domain. Results arrive
// already ranked by score from ragapp.Service.Search; filtering preserves that
// order. A nil underlying service returns (nil, nil).
func (a *VaultRAGAdapter) Search(ctx context.Context, query, domain string, k int) ([]kbapp.VaultHit, error) {
	if a == nil || a.svc == nil {
		return nil, nil
	}

	// Use SearchVault so the namespace filter is applied SQL-side before the
	// top-k cut — prevents vault chunks from being crowded out by code entities
	// in the global store (workspace_id="").
	results, err := a.svc.SearchVault(ctx, a.workspaceID, query, k)
	if err != nil {
		return nil, err
	}

	hits := make([]kbapp.VaultHit, 0, len(results))
	for _, r := range results {
		meta := r.Chunk.Metadata
		if domain != "" && meta[vaultMetaDomain] != domain {
			continue
		}
		hits = append(hits, kbapp.VaultHit{
			Score:  r.Score,
			Title:  meta[vaultMetaTitle],
			CardID: meta[vaultMetaCardID],
			EpicID: meta[vaultMetaEpicID],
			Source: meta[vaultMetaSource],
		})
	}
	return hits, nil
}

