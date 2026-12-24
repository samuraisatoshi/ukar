package vector

import "context"

// OracleStore persists and searches oracle embeddings in a dedicated table.
// Oracle documents are globally shared — they carry governance and pattern
// documentation that applies to all workspaces. Unlike VectorStore, this
// interface has no workspace_id parameter: oracle is always global.
type OracleStore interface {
	// UpsertOracle inserts or replaces oracle embeddings keyed by ID.
	UpsertOracle(ctx context.Context, items ...Embedding) error

	// SearchOracle returns the top-k oracle embeddings most similar to query,
	// using cosine similarity (higher score = closer match).
	// Returns ErrEmptyQuery, ErrInvalidK, or ErrDimensionMismatch on bad inputs.
	SearchOracle(ctx context.Context, query []float32, k int) ([]Match, error)

	// DeleteOracle removes oracle embeddings by ID.
	DeleteOracle(ctx context.Context, ids ...string) error
}

// OracleGetter reads one oracle embedding row by ID (no vector). found is false
// when no row has that ID; err is only a store failure.
type OracleGetter interface {
	GetOracle(ctx context.Context, id string) (m Match, found bool, err error)
}
