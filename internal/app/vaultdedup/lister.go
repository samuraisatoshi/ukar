package vaultdedup

import (
	"context"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// ChunkLister is the secondary port through which the async dedup job (see
// DedupJobManager) obtains every chunk indexed in a workspace's vault
// namespace — a full paginated scan, never a similarity search. This is
// deliberately its own narrow port (ISP) rather than a new method on
// vector.VectorStore: that interface already has fakes across
// internal/app/rag, internal/app/domainmap and infra postgres tests, and
// CT-CHUNKER-2 already established the precedent of NOT widening it for
// exactly this reason (see widenPoolForFilter's doc comment in
// internal/infra/httpapi/rag/metadata.go). The postgres implementation
// (internal/infra/postgres/vault_chunk_lister.go) queries the embeddings
// table directly instead.
type ChunkLister interface {
	// ListVaultChunks returns up to limit chunks for workspaceID's vault
	// namespace with ID greater than afterID (keyset pagination, ascending ID
	// order) — deterministic and resumable in batches. afterID="" starts from
	// the beginning. An empty (non-nil-error) result means the scan reached
	// the end.
	ListVaultChunks(ctx context.Context, workspaceID, afterID string, limit int) ([]domrag.Chunk, error)
}
