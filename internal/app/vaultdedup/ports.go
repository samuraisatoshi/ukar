// Package vaultdedup detects candidate duplicate documents in the indexed
// vault corpus. Pure Go: no HTTP, no LLM. Candidate generation goes through
// the existing ANN vector-search port (sub-linear, never a manual O(n^2)
// walk over the full embedding set) and every candidate pair requires a
// structural confirmation signal before it is surfaced as a decided
// proposal — embedding similarity alone never decides (see Engine.Propose).
package vaultdedup

import (
	"context"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// VaultSearcher is the secondary port through which Engine generates
// candidates. It is satisfied structurally (no import needed) by
// *ragapp.Service (internal/app/rag) — vaultdedup depends only on this
// narrow interface (DIP), wired at the composition root. Tests supply a
// fake.
type VaultSearcher interface {
	// SearchVault returns the top-k nearest chunks to query within the vault
	// namespace of workspaceID, ordered by descending score. Same contract as
	// ragapp.Service.SearchVault (internal/app/rag/service.go).
	SearchVault(ctx context.Context, workspaceID, query string, k int) ([]domrag.Result, error)
}
