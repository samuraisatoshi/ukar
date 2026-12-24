// Package rag provides infrastructure adapters for the RAG bounded context.
// workspace_adapters.go contains tenant-scoped (per-workspace) adapters that
// satisfy the secondary ports required by tipapp and kbapp. They bypass
// ragapp.Service.Index — which uses workspace_id = "" (global) — and write
// directly to the vector store with the caller-supplied workspaceID.
package rag

import (
	"context"
	"fmt"
	"strings"

	tipdom "github.com/samuraisatoshi/ukar/internal/domain/tip"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// WorkspaceTipRAGAdapter implements tipapp.RAGIndexer using direct embedder
// and vector-store access so that embeddings are scoped to a workspace tenant.
//
// Search hydrates []tip.Tip by listing the workspace repository and filtering
// by the document IDs returned from the vector search. This is correct and
// efficient because workspace tip corpora are expected to be small (hundreds).
type WorkspaceTipRAGAdapter struct {
	embedder inference.Embedder
	store    vector.VectorStore
	tipRepo  tipdom.TipRepository
}

// NewWorkspaceTipRAGAdapter constructs a WorkspaceTipRAGAdapter. All three
// parameters are required; passing nil causes a nil-pointer panic at first use.
func NewWorkspaceTipRAGAdapter(e inference.Embedder, s vector.VectorStore, r tipdom.TipRepository) *WorkspaceTipRAGAdapter {
	return &WorkspaceTipRAGAdapter{embedder: e, store: s, tipRepo: r}
}

// Index embeds content and upserts a workspace-scoped embedding into the
// vector store. The docID (tip UUID) is stored in metadata so it can be
// matched back to the Tip aggregate during Search hydration.
func (a *WorkspaceTipRAGAdapter) Index(ctx context.Context, docID, workspaceID, content string) error {
	vec, err := a.embedder.Embed(ctx, content)
	if err != nil {
		return fmt.Errorf("tip_rag: embed: %w", err)
	}
	return a.store.Upsert(ctx, vector.Embedding{
		ID:          docID,
		WorkspaceID: workspaceID,
		Namespace:   tipNamespace,
		Vector:      vec,
		Metadata:    map[string]string{"_docId": docID, "_text": content},
	})
}

// Delete is a no-op; the postgres vector store does not yet expose a delete
// API. The embedding becomes unreachable after the tip is removed from the
// repository, so orphaned vectors are harmless until a future sweep.
func (a *WorkspaceTipRAGAdapter) Delete(_ context.Context, _ string) error { return nil }

// Search embeds query, retrieves the top-k workspace-scoped matches from the
// vector store, and hydrates the matching Tip aggregates from the repository.
func (a *WorkspaceTipRAGAdapter) Search(ctx context.Context, workspaceID, query string, k int) ([]tipdom.Tip, error) {
	vec, err := a.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("tip_rag: embed query: %w", err)
	}
	matches, err := searchOwnNamespace(ctx, a.store, workspaceID, tipNamespace, vec, k)
	if err != nil {
		return nil, fmt.Errorf("tip_rag: search: %w", err)
	}
	if len(matches) == 0 {
		return nil, nil
	}
	idSet := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		if id := m.Metadata["_docId"]; id != "" {
			idSet[id] = struct{}{}
		}
	}
	all, err := a.tipRepo.List(ctx, workspaceID, "")
	if err != nil {
		return nil, fmt.Errorf("tip_rag: list: %w", err)
	}
	result := make([]tipdom.Tip, 0, len(idSet))
	for _, t := range all {
		if _, ok := idSet[t.ID]; ok {
			result = append(result, t)
		}
	}
	return result, nil
}

// ---------------------------------------------------------------------------

// WorkspaceKBRAGAdapter implements kbapp.RAGIndexer using direct embedder and
// vector-store access for tenant-scoped KB indexing and search.
//
// KB documents are indexed with compound doc IDs ("{kbID}:problem" and
// "{kbID}:solution") to support dual-indexing. Search deduplicates by KB entry
// ID (prefix before ":") and returns the unique KB entry IDs only.
type WorkspaceKBRAGAdapter struct {
	embedder inference.Embedder
	store    vector.VectorStore
}

// NewWorkspaceKBRAGAdapter constructs a WorkspaceKBRAGAdapter.
func NewWorkspaceKBRAGAdapter(e inference.Embedder, s vector.VectorStore) *WorkspaceKBRAGAdapter {
	return &WorkspaceKBRAGAdapter{embedder: e, store: s}
}

// Index embeds text and upserts a workspace-scoped embedding. docID may carry
// a ":problem" or ":solution" suffix for dual-indexing; it is stored verbatim.
func (a *WorkspaceKBRAGAdapter) Index(ctx context.Context, docID, workspaceID, text string) error {
	vec, err := a.embedder.Embed(ctx, text)
	if err != nil {
		return fmt.Errorf("kb_rag: embed: %w", err)
	}
	return a.store.Upsert(ctx, vector.Embedding{
		ID:          docID,
		WorkspaceID: workspaceID,
		Namespace:   kbNamespace,
		Vector:      vec,
		Metadata:    map[string]string{"_docId": docID, "_text": text},
	})
}

// Delete is a no-op for the same reason as WorkspaceTipRAGAdapter.Delete.
func (a *WorkspaceKBRAGAdapter) Delete(_ context.Context, _ string) error { return nil }

// Search returns the unique KB entry IDs (de-duplicated from compound doc IDs)
// that are semantically closest to query within workspaceID.
func (a *WorkspaceKBRAGAdapter) Search(ctx context.Context, workspaceID, query string, k int) ([]string, error) {
	vec, err := a.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("kb_rag: embed query: %w", err)
	}
	matches, err := searchOwnNamespace(ctx, a.store, workspaceID, kbNamespace, vec, k)
	if err != nil {
		return nil, fmt.Errorf("kb_rag: search: %w", err)
	}
	seen := make(map[string]struct{}, len(matches))
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		raw := m.Metadata["_docId"]
		if raw == "" {
			continue
		}
		kbID, _, _ := strings.Cut(raw, ":")
		if kbID == "" {
			kbID = raw
		}
		if _, dup := seen[kbID]; dup {
			continue
		}
		seen[kbID] = struct{}{}
		ids = append(ids, kbID)
	}
	return ids, nil
}
