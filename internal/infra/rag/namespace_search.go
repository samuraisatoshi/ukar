package rag

import (
	"context"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// Namespaces the KB and tip adapters index under, and search in.
const (
	kbNamespace  = "kb"
	tipNamespace = "tip"
)

// legacyNamespace: rows indexed before migration 0072 carry an empty namespace
// (vault 12-Scope-Docs/CD-KB-SEARCH-NAMESPACE-SCOPE).
const legacyNamespace = ""

// searchOwnNamespace returns the top-k matches in namespace and in the legacy empty
// namespace, best first; a workspace-wide search lets other kinds crowd them out.
func searchOwnNamespace(ctx context.Context, store vector.VectorStore, workspaceID, namespace string, query []float32, k int) ([]vector.Match, error) {
	own, err := store.SearchInWorkspace(ctx, workspaceID, namespace, query, k)
	if err != nil {
		return nil, err
	}
	legacy, err := store.SearchInWorkspace(ctx, workspaceID, legacyNamespace, query, k)
	if err != nil {
		return nil, err
	}
	merged := make([]vector.Match, 0, len(own)+len(legacy))
	merged = append(merged, own...)
	merged = append(merged, legacy...)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Score > merged[j].Score })
	if len(merged) > k {
		merged = merged[:k]
	}
	return merged, nil
}
