package ragapp_test

// vault_isolation_test.go validates the workspace×namespace isolation contract
// introduced by EP-080. These are unit tests using in-memory fakes — the
// integration layer (pgvector) is covered by vectorstore_integration_test.go.

import (
	"context"
	"errors"
	"testing"
	"time"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// fakeIsolationStore is an in-memory VectorStore that tracks upserted items
// so tests can assert on workspace_id and namespace values.
type fakeIsolationStore struct {
	items  []vector.Embedding
	search func(ctx context.Context, workspaceID, namespace string, k int) ([]vector.Match, error)
}

func (f *fakeIsolationStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	f.items = append(f.items, items...)
	return nil
}

func (f *fakeIsolationStore) Search(_ context.Context, _ string, _ []float32, _ int) ([]vector.Match, error) {
	return nil, nil
}

func (f *fakeIsolationStore) SearchInWorkspace(ctx context.Context, workspaceID, namespace string, _ []float32, k int) ([]vector.Match, error) {
	if f.search != nil {
		return f.search(ctx, workspaceID, namespace, k)
	}
	return nil, nil
}

func (f *fakeIsolationStore) LatestIndexedAt(_ context.Context, _, _, _ string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// fakeOracleStore is an in-memory OracleStore for testing IndexOracle/SearchOracle.
type fakeOracleStore struct {
	items []vector.Embedding
}

func (f *fakeOracleStore) UpsertOracle(_ context.Context, items ...vector.Embedding) error {
	f.items = append(f.items, items...)
	return nil
}

func (f *fakeOracleStore) SearchOracle(_ context.Context, _ []float32, _ int) ([]vector.Match, error) {
	return nil, nil
}

func (f *fakeOracleStore) DeleteOracle(_ context.Context, _ ...string) error {
	return nil
}

type fakeIsolationChunker struct{}

func (f *fakeIsolationChunker) Chunk(doc domrag.Document) []domrag.Chunk {
	return []domrag.Chunk{{ID: doc.ID + "#0", DocID: doc.ID, Index: 0, Text: doc.Text, Metadata: doc.Metadata}}
}

type fakeIsolationEmbedder struct{}

func (f *fakeIsolationEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, err := f.Embed(ctx, t)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (f *fakeIsolationEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	vec := make([]float32, 768)
	vec[0] = 1.0
	return vec, nil
}

func (f *fakeIsolationEmbedder) Dimensions() int { return 768 }

func newIsolationSvc(store vector.VectorStore) *ragapp.Service {
	oracle := &fakeOracleStore{}
	return ragapp.NewService(&fakeIsolationChunker{}, &fakeIsolationEmbedder{}, store).
		WithOracleStore(oracle)
}

// TestVaultIsolation_IndexedInCorrectPartition verifies that IndexVault stores
// embeddings with the correct workspace_id and namespace="vault".
func TestVaultIsolation_IndexedInCorrectPartition(t *testing.T) {
	store := &fakeIsolationStore{}
	svc := newIsolationSvc(store)

	err := svc.IndexVault(context.Background(), "WS_A", domrag.Document{ID: "doc-1", Text: "hello vault"})
	if err != nil {
		t.Fatalf("IndexVault: %v", err)
	}
	if len(store.items) == 0 {
		t.Fatal("expected at least 1 item to be upserted")
	}
	item := store.items[0]
	if item.WorkspaceID != "WS_A" {
		t.Errorf("WorkspaceID: got %q, want WS_A", item.WorkspaceID)
	}
	if item.Namespace != "vault" {
		t.Errorf("Namespace: got %q, want vault", item.Namespace)
	}
}

// TestVaultIsolation_SearchScopedToWorkspace verifies that SearchVault queries
// the correct workspace×namespace partition and does not bleed into other workspaces.
func TestVaultIsolation_SearchScopedToWorkspace(t *testing.T) {
	var queriedWS, queriedNS string
	store := &fakeIsolationStore{
		search: func(_ context.Context, ws, ns string, _ int) ([]vector.Match, error) {
			queriedWS, queriedNS = ws, ns
			return nil, nil
		},
	}
	svc := newIsolationSvc(store)

	_, err := svc.SearchVault(context.Background(), "WS_B", "query text", 5)
	if err != nil && !errors.Is(err, domrag.ErrEmptyText) {
		t.Fatalf("SearchVault: %v", err)
	}
	if queriedWS != "WS_B" {
		t.Errorf("SearchInWorkspace workspaceID: got %q, want WS_B", queriedWS)
	}
	if queriedNS != "vault" {
		t.Errorf("SearchInWorkspace namespace: got %q, want vault", queriedNS)
	}
}

// TestVaultIsolation_DifferentWorkspacesSeparated verifies that docs indexed
// into WS_A are never returned by SearchVault(WS_B, ...).
func TestVaultIsolation_DifferentWorkspacesSeparated(t *testing.T) {
	// Only return results for WS_A.
	store := &fakeIsolationStore{
		search: func(_ context.Context, ws, _ string, _ int) ([]vector.Match, error) {
			if ws == "WS_A" {
				return []vector.Match{{ID: "doc-ws-a", Score: 0.9}}, nil
			}
			return nil, nil
		},
	}
	svc := newIsolationSvc(store)

	hitsA, _ := svc.SearchVault(context.Background(), "WS_A", "query", 5)
	hitsB, _ := svc.SearchVault(context.Background(), "WS_B", "query", 5)

	if len(hitsA) == 0 {
		t.Error("WS_A should have results")
	}
	if len(hitsB) != 0 {
		t.Errorf("WS_B must not see WS_A results, got %d", len(hitsB))
	}
}

// TestOracleIsolation_GlobalNamespace verifies that IndexOracle routes to the
// dedicated OracleStore (no workspace_id) and stores with namespace="oracle".
func TestOracleIsolation_GlobalNamespace(t *testing.T) {
	oracleStore := &fakeOracleStore{}
	svc := ragapp.NewService(&fakeIsolationChunker{}, &fakeIsolationEmbedder{}, &fakeIsolationStore{}).
		WithOracleStore(oracleStore)

	err := svc.IndexOracle(context.Background(), domrag.Document{ID: "oracle-1", Text: "governance rule"})
	if err != nil {
		t.Fatalf("IndexOracle: %v", err)
	}
	if len(oracleStore.items) == 0 {
		t.Fatal("expected at least 1 item in oracle store")
	}
	item := oracleStore.items[0]
	if item.Namespace != "oracle" {
		t.Errorf("Oracle Namespace: got %q, want oracle", item.Namespace)
	}
}
