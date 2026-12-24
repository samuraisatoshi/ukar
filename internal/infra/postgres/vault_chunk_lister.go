package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// vaultChunkNamespace is the fixed RAG namespace for vault documents (see
// vaultNamespace in scripts/vault-index/indexer.go and "vault" in
// internal/app/rag/service.go's IndexVault/SearchVault).
const vaultChunkNamespace = "vault"

// Reserved metadata keys mirroring internal/app/rag/service.go's pack/unpack
// (metaText/metaDocID/metaIndex there are unexported constants — duplicated
// here as the same literal string contract rather than imported, since
// internal/infra/postgres must not depend on internal/app/rag).
const (
	vaultMetaText  = "_text"
	vaultMetaDocID = "_docId"
	vaultMetaIndex = "_index"
)

var vaultReservedMetaKeys = map[string]bool{
	vaultMetaText:  true,
	vaultMetaDocID: true,
	vaultMetaIndex: true,
}

// VaultChunkLister lists every chunk stored in a workspace's vault namespace
// directly from the embeddings table — a full paginated scan (keyset by id),
// never a similarity search. Implements vaultdedup.ChunkLister (CT-DEDUP-2)
// as its own narrow port rather than a new vector.VectorStore method, per
// CT-CHUNKER-2's precedent against widening that interface (see
// widenPoolForFilter's doc comment in internal/infra/httpapi/rag/metadata.go
// and vaultdedup.ChunkLister's doc comment).
type VaultChunkLister struct {
	pool *pgxpool.Pool
}

// NewVaultChunkLister returns a VaultChunkLister backed by pool.
func NewVaultChunkLister(pool *pgxpool.Pool) *VaultChunkLister {
	return &VaultChunkLister{pool: pool}
}

// ListVaultChunks returns up to limit chunks for workspaceID's vault
// namespace with id > afterID, ordered ascending by id — keyset pagination,
// deterministic and resumable across calls. afterID="" starts from the
// beginning (an empty string sorts before every non-empty id).
func (l *VaultChunkLister) ListVaultChunks(ctx context.Context, workspaceID, afterID string, limit int) ([]domrag.Chunk, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("vault_chunk_lister: limit must be > 0, got %d", limit)
	}

	const q = `
SELECT id, metadata
FROM embeddings
WHERE workspace_id = $1 AND namespace = $2 AND id > $3
ORDER BY id ASC
LIMIT $4`

	rows, err := l.pool.Query(ctx, q, workspaceID, vaultChunkNamespace, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("vault_chunk_lister: query: %w", err)
	}
	defer rows.Close()

	var chunks []domrag.Chunk
	for rows.Next() {
		var (
			id       string
			metaJSON []byte
		)
		if err := rows.Scan(&id, &metaJSON); err != nil {
			return nil, fmt.Errorf("vault_chunk_lister: scan row: %w", err)
		}

		var meta map[string]string
		if err := json.Unmarshal(metaJSON, &meta); err != nil {
			return nil, fmt.Errorf("vault_chunk_lister: unmarshal metadata id=%q: %w", id, err)
		}

		userMeta := make(map[string]string, len(meta))
		for k, v := range meta {
			if !vaultReservedMetaKeys[k] {
				userMeta[k] = v
			}
		}
		idx, _ := strconv.Atoi(meta[vaultMetaIndex])

		chunks = append(chunks, domrag.Chunk{
			ID:       id,
			DocID:    meta[vaultMetaDocID],
			Index:    idx,
			Text:     meta[vaultMetaText],
			Metadata: userMeta,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("vault_chunk_lister: rows error: %w", err)
	}

	return chunks, nil
}
