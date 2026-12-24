package ragapp

import (
	"context"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// fakeWorkspaceNSStore is workspace+namespace-aware (unlike fakeStore's stub
// SearchInWorkspace), needed to meaningfully test IndexContract/SearchContract
// — insertion order preserved, ID-keyed upsert overwrites in place (mirrors
// pgvector's ON CONFLICT (id) DO UPDATE).
type fakeWorkspaceNSStore struct {
	order []string
	data  map[string]vector.Embedding
}

func newFakeWorkspaceNSStore() *fakeWorkspaceNSStore {
	return &fakeWorkspaceNSStore{data: make(map[string]vector.Embedding)}
}

func (s *fakeWorkspaceNSStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	for _, item := range items {
		if _, exists := s.data[item.ID]; !exists {
			s.order = append(s.order, item.ID)
		}
		s.data[item.ID] = item
	}
	return nil
}

func (s *fakeWorkspaceNSStore) Search(_ context.Context, _ string, _ []float32, _ int) ([]vector.Match, error) {
	return nil, nil
}

func (s *fakeWorkspaceNSStore) SearchInWorkspace(_ context.Context, workspaceID, namespace string, _ []float32, k int) ([]vector.Match, error) {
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

func (s *fakeWorkspaceNSStore) LatestIndexedAt(_ context.Context, _, _, _ string) (t time.Time, ok bool, err error) {
	return time.Time{}, false, nil
}

func TestService_IndexContract_UsesContractsNamespace(t *testing.T) {
	store := newFakeWorkspaceNSStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store).WithContractChunker(fakeChunker{})

	err := svc.IndexContract(context.Background(), "acme-api", domrag.Document{
		ID: "contracts/menu-api.md", Text: "section one\n\nsection two",
		Metadata: map[string]string{"contract_id": "contracts/menu-api.md", "current_version": "1.0.0"},
	})
	if err != nil {
		t.Fatalf("IndexContract: %v", err)
	}
	for _, id := range store.order {
		emb := store.data[id]
		if emb.Namespace != "contracts" {
			t.Fatalf("chunk %q namespace = %q, want contracts", id, emb.Namespace)
		}
		if emb.WorkspaceID != "acme-api" {
			t.Fatalf("chunk %q workspace = %q, want acme-api", id, emb.WorkspaceID)
		}
	}
}

func TestService_IndexContract_ReindexRefreshesCurrentVersionOnEveryChunk(t *testing.T) {
	store := newFakeWorkspaceNSStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store).WithContractChunker(fakeChunker{})
	ctx := context.Background()

	doc := domrag.Document{ID: "contracts/menu-api.md", Text: "section one\n\nsection two",
		Metadata: map[string]string{"contract_id": "contracts/menu-api.md", "current_version": "1.0.0"}}
	if err := svc.IndexContract(ctx, "acme-api", doc); err != nil {
		t.Fatalf("first IndexContract: %v", err)
	}

	// Reindex after a version bump — same chunk IDs (same sections), fresh
	// current_version. This must overwrite EVERY existing chunk, not just add
	// new ones, or a search could surface a stale version (card AC).
	doc.Metadata["current_version"] = "2.0.0"
	if err := svc.IndexContract(ctx, "acme-api", doc); err != nil {
		t.Fatalf("second IndexContract: %v", err)
	}

	if len(store.order) != 2 {
		t.Fatalf("got %d distinct chunk IDs after reindex, want 2 (upsert-by-ID, not duplicated)", len(store.order))
	}
	for _, id := range store.order {
		if v := store.data[id].Metadata["current_version"]; v != "2.0.0" {
			t.Errorf("chunk %q current_version = %q, want 2.0.0 (stale after reindex)", id, v)
		}
	}
}

func TestService_SearchContract_ScopedToOwnerWorkspace(t *testing.T) {
	store := newFakeWorkspaceNSStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store).WithContractChunker(fakeChunker{})
	ctx := context.Background()

	if err := svc.IndexContract(ctx, "acme-api", domrag.Document{ID: "c1", Text: "menu contract text",
		Metadata: map[string]string{"contract_id": "c1"}}); err != nil {
		t.Fatalf("index c1: %v", err)
	}
	if err := svc.IndexContract(ctx, "OTHER-WS", domrag.Document{ID: "c2", Text: "other contract text",
		Metadata: map[string]string{"contract_id": "c2"}}); err != nil {
		t.Fatalf("index c2: %v", err)
	}

	results, err := svc.SearchContract(ctx, "acme-api", "menu contract text", 10, "")
	if err != nil {
		t.Fatalf("SearchContract: %v", err)
	}
	for _, r := range results {
		if r.Chunk.Metadata["contract_id"] == "c2" {
			t.Fatal("SearchContract leaked a chunk from a different owner_workspace_id")
		}
	}
	if len(results) == 0 {
		t.Fatal("expected at least one result for acme-api's own contract")
	}
}

func TestService_SearchContract_FiltersByContractID(t *testing.T) {
	store := newFakeWorkspaceNSStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store).WithContractChunker(fakeChunker{})
	ctx := context.Background()

	if err := svc.IndexContract(ctx, "acme-api", domrag.Document{ID: "c1", Text: "alpha section\n\nalpha section two",
		Metadata: map[string]string{"contract_id": "c1"}}); err != nil {
		t.Fatalf("index c1: %v", err)
	}
	if err := svc.IndexContract(ctx, "acme-api", domrag.Document{ID: "c2", Text: "alpha section\n\nalpha section two",
		Metadata: map[string]string{"contract_id": "c2"}}); err != nil {
		t.Fatalf("index c2: %v", err)
	}

	results, err := svc.SearchContract(ctx, "acme-api", "alpha section", 10, "c1")
	if err != nil {
		t.Fatalf("SearchContract: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected results for contract c1")
	}
	for _, r := range results {
		if r.Chunk.Metadata["contract_id"] != "c1" {
			t.Fatalf("result leaked chunk from contract_id=%q, want only c1", r.Chunk.Metadata["contract_id"])
		}
	}
}

func TestService_SearchContract_EmptyQuery_ReturnsErrEmptyText(t *testing.T) {
	svc := NewService(fakeChunker{}, fakeEmbedder{}, newFakeWorkspaceNSStore())
	_, err := svc.SearchContract(context.Background(), "acme-api", "", 10, "")
	if err != domrag.ErrEmptyText {
		t.Fatalf("error = %v, want domrag.ErrEmptyText", err)
	}
}

func TestService_IndexContract_FallsBackToDefaultChunkerWhenNotSet(t *testing.T) {
	store := newFakeWorkspaceNSStore()
	svc := NewService(fakeChunker{}, fakeEmbedder{}, store) // no WithContractChunker

	err := svc.IndexContract(context.Background(), "acme-api", domrag.Document{
		ID: "c1", Text: "section one\n\nsection two", Metadata: map[string]string{"contract_id": "c1"},
	})
	if err != nil {
		t.Fatalf("IndexContract: %v", err)
	}
	if len(store.order) != 2 {
		t.Fatalf("got %d chunks, want 2 (default fakeChunker splits on blank lines)", len(store.order))
	}
}
