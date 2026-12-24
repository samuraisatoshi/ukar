package vector

import (
	"context"
	"errors"
)

// RRFK is the standard Reciprocal Rank Fusion smoothing constant.
const RRFK = 60

// ErrEmptyWorkspace is returned when a tenant-scoped search omits workspace_id.
var ErrEmptyWorkspace = errors.New("vector: workspace_id is required")

// HybridQuery configures a tenant-scoped hybrid search combining pgvector
// cosine similarity, Postgres full-text search, and exact/trigram symbol match.
type HybridQuery struct {
	WorkspaceID    string
	Namespace      string
	QueryText      string
	QueryVector    []float32
	Source         string
	MetadataFilter map[string]string
	K              int
}

// HybridMatch is a fused result returned by HybridSearcher.
type HybridMatch struct {
	ID          string
	Score       float32
	VectorRank  int
	LexicalRank int
	TrigramRank int
	Metadata    map[string]string
}

// HybridSearcher defines SQL-level hybrid retrieval and pre-filtered vector search.
// Implementations enforce workspace_id and metadata filters BEFORE top-k limits.
type HybridSearcher interface {
	SearchHybrid(ctx context.Context, q HybridQuery) ([]HybridMatch, error)
	SearchFiltered(ctx context.Context, workspaceID, namespace, source string, query []float32, k int) ([]Match, error)
}

// ComputeRRFScore computes the Reciprocal Rank Fusion score for 1-based ranks.
// Non-positive ranks represent absence from a channel and contribute 0.
func ComputeRRFScore(k int, ranks ...int) float64 {
	if k <= 0 {
		return 0
	}
	var total float64
	for _, r := range ranks {
		if r > 0 {
			total += 1.0 / float64(k+r)
		}
	}
	return total
}
