// Package vector defines the domain port for embedding storage and similarity
// search. The pgvector adapter (infra) implements VectorStore; the domain
// depends only on this interface (Dependency Inversion). stdlib-only — the
// domain knows nothing about Postgres/pgvector.
package vector

import (
	"context"
	"errors"
	"time"
)

// Dimensions is the fixed embedding width (embeddinggemma → 768). It is part
// of the port contract: Upsert/Search reject vectors of any other length at the
// boundary with ErrDimensionMismatch, turning a misconfigured model into a
// clear error instead of an opaque storage failure.
const Dimensions = 768

var (
	// ErrEmptyQuery is returned when a search query vector is empty.
	ErrEmptyQuery = errors.New("vector: empty query")
	// ErrInvalidK is returned when the requested result count is <= 0.
	ErrInvalidK = errors.New("vector: k must be > 0")
	// ErrDimensionMismatch is returned when a vector's length != Dimensions.
	ErrDimensionMismatch = errors.New("vector: dimension mismatch")
	// ErrOracleNamespaceForbidden is returned when a caller attempts to store
	// namespace="oracle" through VectorStore. Oracle data must go through OracleStore.
	ErrOracleNamespaceForbidden = errors.New("vector: namespace=oracle is reserved for OracleStore")
)

// Embedding is a stored vector with identity, owning workspace, namespace, and metadata.
type Embedding struct {
	ID string
	// WorkspaceID scopes the embedding to a tenant. Empty = the global store.
	// Search is filtered by this in SQL so top-k never spans tenants.
	WorkspaceID string
	// Namespace is the data category within a workspace (e.g. "vault", "code",
	// "infra-topology"). Combined with WorkspaceID it forms the two-dimensional
	// partition key: workspace × namespace. namespace="oracle" is forbidden here
	// — use OracleStore instead.
	Namespace string
	Vector    []float32
	Metadata  map[string]string
}

// Match is a search hit with its similarity score (cosine; higher = closer).
type Match struct {
	ID       string
	Score    float32
	Metadata map[string]string
}

// VectorStore persists embeddings and runs similarity search. Implemented by
// the pgvector adapter in a later card.
type VectorStore interface {
	// Upsert inserts or replaces embeddings keyed by ID.
	Upsert(ctx context.Context, items ...Embedding) error

	// Search returns the top-k matches for query within workspaceID, ordered by
	// descending score. The workspace predicate is applied in SQL before the
	// top-k limit, so results never span tenants and one tenant cannot starve
	// another's recall. Returns ErrEmptyQuery when query is empty, ErrInvalidK
	// when k <= 0, and ErrDimensionMismatch when len(query) != Dimensions.
	Search(ctx context.Context, workspaceID string, query []float32, k int) ([]Match, error)

	// SearchInWorkspace returns the top-k matches scoped to workspaceID × namespace.
	// Both axes are applied as SQL predicates before LIMIT so cross-partition
	// bleed is impossible.
	SearchInWorkspace(ctx context.Context, workspaceID, namespace string, query []float32, k int) ([]Match, error)

	// LatestIndexedAt returns the timestamp of the most recently stored embedding
	// for source within workspaceID×namespace. ok=false when no match exists
	// (file not indexed). Callers use this for freshness checks (mtime vs indexed_at).
	LatestIndexedAt(ctx context.Context, workspaceID, namespace, source string) (t time.Time, ok bool, err error)
}
