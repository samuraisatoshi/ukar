package ragapp

import (
	"context"
	"sort"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

const defaultRerankTimeout = 800 * time.Millisecond

// LLMRerankClient scores relevance of candidate texts against query (expected in [0, 1]).
type LLMRerankClient interface {
	ScoreRelevance(ctx context.Context, query string, texts []string) ([]float64, error)
}

// OptionalLLMReranker runs a strictly timeout-bounded local rerank pass.
// On nil client, error, timeout, or length mismatch it returns the input slice
// unchanged so search never fails when Ollama is busy or offline.
type OptionalLLMReranker struct {
	client  LLMRerankClient
	timeout time.Duration
}

// NewOptionalLLMReranker builds an OptionalLLMReranker (timeout <= 0 defaults to 800ms).
func NewOptionalLLMReranker(client LLMRerankClient, timeout time.Duration) *OptionalLLMReranker {
	if timeout <= 0 {
		timeout = defaultRerankTimeout
	}
	return &OptionalLLMReranker{client: client, timeout: timeout}
}

// Rerank blends optional LLM relevance scores into nodes under a strict timeout.
func (r *OptionalLLMReranker) Rerank(ctx context.Context, query string, nodes []domrag.EvidenceNode) []domrag.EvidenceNode {
	if r == nil || r.client == nil || len(nodes) <= 1 {
		return nodes
	}
	rctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	texts := make([]string, len(nodes))
	for i, n := range nodes {
		texts[i] = n.Title + "\n" + n.Content
	}
	scores, err := r.client.ScoreRelevance(rctx, query, texts)
	if err != nil || len(scores) != len(nodes) || rctx.Err() != nil {
		return nodes
	}

	out := make([]domrag.EvidenceNode, len(nodes))
	for i, n := range nodes {
		llm := scores[i]
		if llm < 0 {
			llm = 0
		}
		if llm > 1 {
			llm = 1
		}
		n.Score = 0.70*n.Score + 0.30*llm
		out[i] = n
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Provenance != out[j].Provenance {
			return out[i].Provenance > out[j].Provenance
		}
		return out[i].ID < out[j].ID
	})
	return out
}
