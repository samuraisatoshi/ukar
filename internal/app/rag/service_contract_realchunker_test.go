// Package ragapp_test exercises IndexContract/SearchContract against the
// REAL production chunker.ContractChunker (not a test-local paragraph-split
// fake) — the internal service_contract_test.go proves the upsert-by-ID
// overwrite mechanics generically, this file proves the real H2 chunker
// produces stable, reindex-safe chunk IDs (CD-CONTRACT-F1 review finding).
package ragapp_test

import (
	"context"
	"testing"
	"time"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

type realChunkerFakeEmbedder struct{}

func (realChunkerFakeEmbedder) Dimensions() int { return 4 }
func (e realChunkerFakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	v := make([]float32, 4)
	for i, r := range text {
		v[i%4] += float32(r)
	}
	return v, nil
}
func (e realChunkerFakeEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, _ := e.Embed(ctx, t)
		out[i] = v
	}
	return out, nil
}

type realChunkerFakeStore struct {
	order []string
	data  map[string]vector.Embedding
}

func (s *realChunkerFakeStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	if s.data == nil {
		s.data = make(map[string]vector.Embedding)
	}
	for _, item := range items {
		if _, exists := s.data[item.ID]; !exists {
			s.order = append(s.order, item.ID)
		}
		s.data[item.ID] = item
	}
	return nil
}
func (s *realChunkerFakeStore) Search(_ context.Context, _ string, _ []float32, _ int) ([]vector.Match, error) {
	return nil, nil
}
func (s *realChunkerFakeStore) SearchInWorkspace(_ context.Context, workspaceID, namespace string, _ []float32, k int) ([]vector.Match, error) {
	out := make([]vector.Match, 0, k)
	for _, id := range s.order {
		if len(out) >= k {
			break
		}
		emb := s.data[id]
		if emb.WorkspaceID != workspaceID || emb.Namespace != namespace {
			continue
		}
		out = append(out, vector.Match{ID: emb.ID, Score: 1.0, Metadata: emb.Metadata})
	}
	return out, nil
}
func (s *realChunkerFakeStore) LatestIndexedAt(_ context.Context, _, _, _ string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

const realChunkerDoc = `## Descrição

Contrato REST da API de cardápio.

## Shape/Schema

{"id": "string"}

## Dependentes conhecidos

- BACK-END
`

func TestIndexContract_RealContractChunker_ReindexOverwritesSameChunkIDs(t *testing.T) {
	store := &realChunkerFakeStore{}
	svc := ragapp.NewService(chunker.New(512, 0), realChunkerFakeEmbedder{}, store).
		WithContractChunker(chunker.NewContractChunker())
	ctx := context.Background()

	meta := map[string]string{"contract_id": "contracts/menu-api.md", "current_version": "1.0.0"}
	doc := domrag.Document{ID: "contracts/menu-api.md", Text: realChunkerDoc, Metadata: meta}
	if err := svc.IndexContract(ctx, "acme-api", doc); err != nil {
		t.Fatalf("first IndexContract: %v", err)
	}
	firstCount := len(store.order)
	if firstCount != 3 {
		t.Fatalf("got %d chunks from real ContractChunker, want 3 (one per H2 section)", firstCount)
	}

	// Reindex after a version bump — real chunker, same 3 sections, same IDs.
	meta2 := map[string]string{"contract_id": "contracts/menu-api.md", "current_version": "2.0.0"}
	doc2 := domrag.Document{ID: "contracts/menu-api.md", Text: realChunkerDoc, Metadata: meta2}
	if err := svc.IndexContract(ctx, "acme-api", doc2); err != nil {
		t.Fatalf("second IndexContract: %v", err)
	}

	if len(store.order) != firstCount {
		t.Fatalf("got %d distinct chunk IDs after reindex, want %d (real chunker must reuse the same IDs, not create new ones)", len(store.order), firstCount)
	}
	for _, id := range store.order {
		if v := store.data[id].Metadata["current_version"]; v != "2.0.0" {
			t.Errorf("chunk %q current_version = %q, want 2.0.0 after reindex with the real ContractChunker", id, v)
		}
	}
}

func TestIndexContract_NoH2Sections_FailsLoudRatherThanSilentlyIndexingNothing(t *testing.T) {
	store := &realChunkerFakeStore{}
	svc := ragapp.NewService(chunker.New(512, 0), realChunkerFakeEmbedder{}, store).
		WithContractChunker(chunker.NewContractChunker())

	err := svc.IndexContract(context.Background(), "acme-api", domrag.Document{
		ID: "contracts/malformed.md", Text: "just plain text, no H2 headings at all",
	})
	if err == nil {
		t.Fatal("IndexContract must return an error when a non-empty document produces zero chunks, not silently report success")
	}
}
