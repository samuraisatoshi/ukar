package main

import (
	"context"
	"strings"

	kbdomain "github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// kbAdvisoryAdapter implements wshttp.KBAdvisoryPort using the vector store and
// KB repository. Deduplicates compound IDs ("{id}:problem" / "{id}:solution")
// and filters to published entries only.
type kbAdvisoryAdapter struct {
	embedder inference.Embedder
	store    vector.VectorStore
	repo     kbdomain.KBRepository
}

func newKBAdvisoryAdapter(e inference.Embedder, s vector.VectorStore, r kbdomain.KBRepository) *kbAdvisoryAdapter {
	return &kbAdvisoryAdapter{embedder: e, store: s, repo: r}
}

func (a *kbAdvisoryAdapter) SearchScored(ctx context.Context, workspaceID, query string, k int) ([]wshttp.KBAdvisoryHit, error) {
	vec, err := a.embedder.Embed(ctx, query)
	if err != nil {
		return nil, err
	}
	matches, err := a.store.SearchInWorkspace(ctx, workspaceID, "kb", vec, k*2)
	if err != nil {
		return nil, err
	}

	// Deduplicate: strip ":problem"/":solution" suffix, keep max score per entry.
	seen := make(map[string]float32, len(matches))
	for _, m := range matches {
		id := strings.SplitN(m.ID, ":", 2)[0]
		if m.Score > seen[id] {
			seen[id] = m.Score
		}
	}

	hits := make([]wshttp.KBAdvisoryHit, 0, k)
	for id, score := range seen {
		if len(hits) >= k {
			break
		}
		entry, err := a.repo.Get(ctx, id)
		if err != nil || entry.Status != kbdomain.KBPublished {
			continue
		}
		hits = append(hits, wshttp.KBAdvisoryHit{
			Problem:  entry.Problem,
			Solution: entry.Solution,
			Score:    score,
		})
	}
	return hits, nil
}
