package kbapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// VaultRAGPort is the read-side port for the vault RAG namespace.
// Implemented by the infra adapter; injected at composition root.
type VaultRAGPort interface {
	// Search returns the top-k vault chunks most similar to query,
	// filtered to documents whose metadata["domain"] equals domain.
	// An empty domain searches across all domains. Returns an empty slice
	// (not error) when the vault namespace is empty.
	Search(ctx context.Context, query, domain string, k int) ([]VaultHit, error)
}

// VaultHit is a single vault-similarity result.
type VaultHit struct {
	Score  float32
	Title  string
	CardID string
	EpicID string
	Source string
}

const (
	// vaultBlockThreshold is the cosine similarity at or above which a
	// matching scope doc raises a BLOCKING grooming gate.
	vaultBlockThreshold = float32(0.82)
	// vaultAdvisoryThreshold is the lower bound for surfacing a non-blocking
	// advisory about a similar scope doc.
	vaultAdvisoryThreshold = float32(0.70)
)

// vaultSimilarityGate queries the vault RAG namespace for scope docs similar to
// the card under grooming, blocking on near-duplicates and advising on partial
// overlaps. It mirrors the structure of toolIntegrityGate.
type vaultSimilarityGate struct {
	rag VaultRAGPort
}

// check queries the vault and returns:
//   - (*kanban.Gate, "", nil)     when similarity ≥ 0.82 → BLOCKING gate
//   - (nil, "advisory: ...", nil) when 0.70 ≤ score < 0.82
//   - (nil, "", nil)              when score < 0.70 or vault empty
//   - (nil, "", err)              on search error (non-blocking; caller surfaces
//     it as an advisory)
func (g *vaultSimilarityGate) check(ctx context.Context, c kanban.Card) (*kanban.Gate, string, error) {
	if g.rag == nil {
		return nil, "", nil
	}

	query := buildSearchQuery(c.Title, c.Description)
	domain := c.Metadata["domain"]

	hits, err := g.rag.Search(ctx, query, domain, 5)
	if err != nil {
		return nil, "", err
	}

	var advisory *VaultHit
	for i := range hits {
		h := hits[i]
		if h.Score >= vaultBlockThreshold {
			msg := fmt.Sprintf("Scope doc similar existe: %q (card: %s, epic: %s, score: %.2f)",
				h.Title, h.CardID, h.EpicID, h.Score)
			gate, gerr := kanban.NewGate(c.ID, "grooming", "vault-similarity", msg, true, nil)
			if gerr != nil {
				return nil, "", gerr
			}
			return &gate, "", nil
		}
		if h.Score >= vaultAdvisoryThreshold && advisory == nil {
			advisory = &hits[i]
		}
	}

	if advisory != nil {
		return nil, fmt.Sprintf("advisory: scope doc parcialmente similar: %q (card: %s, epic: %s, score: %.2f)",
			advisory.Title, advisory.CardID, advisory.EpicID, advisory.Score), nil
	}

	return nil, "", nil
}

// CheckVaultSimilarity is the public entry point for the handler layer.
// It wraps vaultSimilarityGate.check so callers outside the package can
// invoke the gate without access to the unexported struct.
func CheckVaultSimilarity(ctx context.Context, c kanban.Card, port VaultRAGPort) (*kanban.Gate, string, error) {
	g := &vaultSimilarityGate{rag: port}
	return g.check(ctx, c)
}
