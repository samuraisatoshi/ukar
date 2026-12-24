//go:build integration

package postgres_test

// The whole read path -- real index run, real corpus, real searcher, real search service -- against a
// real (ephemeral) Postgres. Rules under test:
// 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md (Decisions 1, 4, 5, 6).

import (
	"context"

	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	dminfra "github.com/samuraisatoshi/ukar/internal/infra/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestRAGSearch_EndToEnd_ASmallWorkspaceIsAnsweredThroughTheRealIndexAndSearch indexes a big and a small
// workspace with the real run, then searches the small one through the real service: it must get k
// chunks, all its own, with the entity id, text and score the response promises.
func TestRAGSearch_EndToEnd_ASmallWorkspaceIsAnsweredThroughTheRealIndexAndSearch(t *testing.T) {
	pool, entities, relations := dmBoot(t)
	ctx := context.Background()
	const big, small = "e2e-big", "e2e-small"

	vec := make([]float32, 768)
	vec[0] = 1
	embedder := fixedEmbedder{vec: vec}
	ragSvc := ragapp.NewService(chunker.New(512, 0), embedder, postgres.NewVectorStore(pool))
	indexer := dmapp.NewRAGIndexService(entities, relations, dminfra.NewRAGServiceAdapter(ragSvc), runClock{})

	for ws, n := range map[string]int{big: 900, small: 25} {
		mustExec(t, pool, `INSERT INTO dm_entities (workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, content_hash)
			SELECT $1, $1 || '.E' || g, 'func', 'E' || g, 'pkg', '/repo/' || g || '.go', 1, 2, NULL, '{}'::jsonb, 'h' || g FROM generate_series(1, $2::int) g`, ws, n)
		if _, err := indexer.IndexAll(ctx, ws, true); err != nil {
			t.Fatalf("index %s: %v", ws, err)
		}
	}

	search := dmapp.NewRAGSearchService(dminfra.NewRAGSearchAdapter(embedder, postgres.NewPgCorpusSearcher(pool)))
	for _, tc := range []struct {
		ws   string
		k    int
		want int
	}{{small, 20, 20}, {small, 100, 25}, {big, 50, 50}} {
		results, err := search.Search(ctx, tc.ws, "orphan scope prune", tc.k)
		if err != nil {
			t.Fatalf("search %s: %v", tc.ws, err)
		}
		if len(results) != tc.want {
			t.Fatalf("%s k=%d: got %d results, want %d", tc.ws, tc.k, len(results), tc.want)
		}
		for _, r := range results {
			if r.WorkspaceID != tc.ws || !strings.HasPrefix(r.EntityID, tc.ws+".E") {
				t.Fatalf("%s: result %+v belongs to another workspace", tc.ws, r)
			}
			if !strings.Contains(r.Content, "func E") || r.Score < 0.99 {
				t.Fatalf("%s: result %+v lacks the chunk text or the expected score", tc.ws, r)
			}
		}
	}

}
