package main

import (
	"context"

	runbookforgeapp "github.com/samuraisatoshi/ukar/internal/app/runbookforge"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// runbookIndexNamespace isolates runbook embeddings from kb/vault/code in the
// shared vector store, so runbook discovery never pollutes (or is polluted by)
// KB advisory search.
const runbookIndexNamespace = "runbook"

// Compile-time assertions — the adapter satisfies both runbookforge ports.
var _ runbookforgeapp.RunbookIndex = (*runbookIndexAdapter)(nil)
var _ runbookforgeapp.RunbookIndexer = (*runbookIndexAdapter)(nil)

// runbookIndexAdapter implements runbookforgeapp.RunbookIndex +
// runbookforgeapp.RunbookIndexer over the shared embedder + vector store
// (reusing the existing embedding index, not a new one). Mirrors kbAdvisoryAdapter.
type runbookIndexAdapter struct {
	embedder inference.Embedder
	store    vector.VectorStore
}

func newRunbookIndexAdapter(e inference.Embedder, s vector.VectorStore) *runbookIndexAdapter {
	return &runbookIndexAdapter{embedder: e, store: s}
}

// Index embeds skeleton and upserts it under (workspaceID, "runbook") keyed by
// runbookID, carrying the title in metadata for display in search hits.
func (a *runbookIndexAdapter) Index(ctx context.Context, workspaceID, runbookID, title, skeleton string) error {
	vec, err := a.embedder.Embed(ctx, skeleton)
	if err != nil {
		return err
	}
	return a.store.Upsert(ctx, vector.Embedding{
		ID:          runbookID,
		WorkspaceID: workspaceID,
		Namespace:   runbookIndexNamespace,
		Vector:      vec,
		Metadata:    map[string]string{"title": title},
	})
}

// Search embeds query and returns the top-k runbook matches in the workspace.
func (a *runbookIndexAdapter) Search(ctx context.Context, workspaceID, query string, k int) ([]runbookforgeapp.RunbookHit, error) {
	vec, err := a.embedder.Embed(ctx, query)
	if err != nil {
		return nil, err
	}
	matches, err := a.store.SearchInWorkspace(ctx, workspaceID, runbookIndexNamespace, vec, k)
	if err != nil {
		return nil, err
	}
	hits := make([]runbookforgeapp.RunbookHit, 0, len(matches))
	for _, m := range matches {
		hits = append(hits, runbookforgeapp.RunbookHit{
			RunbookID: m.ID,
			Title:     m.Metadata["title"],
			Score:     m.Score,
		})
	}
	return hits, nil
}
