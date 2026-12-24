package raghttp

// rag_test.go — unit tests for RAGHandlers using httptest.
// Uses the same internal package as domainmap_test.go so unexported interfaces
// are accessible; fakes are prefixed "rag" to avoid collisions.

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// compile-time assertion: *ragapp.Service satisfies RAGService.
// Placed here (not in rag.go) to avoid the httpapi package importing app.
var _ RAGService = (*ragapp.Service)(nil)

// ---------------------------------------------------------------------------
// Fake RAGService (prefixed rag to avoid collisions)
// ---------------------------------------------------------------------------

// ragFakeSvc is a controllable RAGService for handler unit tests.
type ragFakeSvc struct {
	indexErr       error
	indexChunksErr error
	results        []domrag.Result
	searchErr      error
	// capture indexed docs and chunks for assertion
	indexed       []domrag.Document
	indexedChunks []domrag.Chunk
	// capture contract calls for assertion (EP-CONTRACT-GOV F1)
	indexedContractOwner  string
	indexedContractDocs   []domrag.Document
	searchedContractOwner string
	searchedContractID    string
	// capture the k actually passed to Search/SearchVault, so tests can assert
	// pool-widening behavior for the doc_class filter (CT-CHUNKER-2).
	searchedK      int
	searchedVaultK int
}

func (f *ragFakeSvc) Index(_ context.Context, docs ...domrag.Document) error {
	f.indexed = append(f.indexed, docs...)
	return f.indexErr
}

func (f *ragFakeSvc) IndexChunks(_ context.Context, chunks ...domrag.Chunk) error {
	f.indexedChunks = append(f.indexedChunks, chunks...)
	return f.indexChunksErr
}

func (f *ragFakeSvc) IndexOracle(_ context.Context, docs ...domrag.Document) error {
	return f.indexErr
}

func (f *ragFakeSvc) IndexVault(_ context.Context, _ string, _ ...domrag.Document) error {
	return f.indexErr
}

func (f *ragFakeSvc) SearchVault(_ context.Context, _, _ string, k int) ([]domrag.Result, error) {
	f.searchedVaultK = k
	return f.results, f.searchErr
}

func (f *ragFakeSvc) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return f.results, f.searchErr
}

func (f *ragFakeSvc) Search(_ context.Context, _ string, k int) ([]domrag.Result, error) {
	f.searchedK = k
	return f.results, f.searchErr
}

func (f *ragFakeSvc) SearchByFile(_ context.Context, _, _, _ string, _ int) ([]domrag.Result, time.Time, bool, error) {
	return f.results, time.Time{}, false, f.searchErr
}

func (f *ragFakeSvc) IndexContract(_ context.Context, ownerWorkspaceID string, docs ...domrag.Document) error {
	f.indexedContractOwner = ownerWorkspaceID
	f.indexedContractDocs = append(f.indexedContractDocs, docs...)
	return f.indexErr
}

func (f *ragFakeSvc) SearchContract(_ context.Context, ownerWorkspaceID, _ string, _ int, contractID string) ([]domrag.Result, error) {
	f.searchedContractOwner = ownerWorkspaceID
	f.searchedContractID = contractID
	return f.results, f.searchErr
}

// ---------------------------------------------------------------------------
// Helpers — reuse jsonBody, decodeBody, postJSON from domainmap_test.go
// ---------------------------------------------------------------------------

func ragMux(svc RAGService) *http.ServeMux {
	mux := http.NewServeMux()
	NewRAGHandlers(svc).Register(mux)
	return mux
}

// ---------------------------------------------------------------------------
// POST /tools/rag.index
// ---------------------------------------------------------------------------

func TestRAGIndex_HappyPath(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragMux(fake)

	docs := []domrag.Document{
		{ID: "doc-1", Text: "hello world"},
		{ID: "doc-2", Text: "foo bar"},
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.index",
		jsonBody(t, map[string]any{"documents": docs}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}

	var resp ragIndexResp
	decodeBody(t, w, &resp)
	if resp.Indexed != 2 {
		t.Errorf("indexed: got %d, want 2", resp.Indexed)
	}
	if len(fake.indexed) != 2 {
		t.Errorf("service received %d docs, want 2", len(fake.indexed))
	}
}

func TestRAGIndex_ServiceError(t *testing.T) {
	fake := &ragFakeSvc{indexErr: errors.New("store unavailable")}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.index",
		jsonBody(t, map[string]any{"documents": []domrag.Document{{ID: "d1", Text: "text"}}}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d, want 500", w.Code)
	}
}

func TestRAGIndex_EmptyDocuments_400(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.index",
		jsonBody(t, map[string]any{"documents": []domrag.Document{}}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("empty docs: got %d, want 400", w.Code)
	}
}

func TestRAGIndex_BadJSON_400(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.index",
		rawBody(t, []byte(`{bad json`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: got %d, want 400", w.Code)
	}
}

// ---------------------------------------------------------------------------
// POST /tools/rag.search
// ---------------------------------------------------------------------------

func TestRAGSearch_HappyPath(t *testing.T) {
	results := []domrag.Result{
		{Chunk: domrag.Chunk{ID: "doc-1#0", Text: "hello"}, Score: 0.95},
		{Chunk: domrag.Chunk{ID: "doc-2#0", Text: "world"}, Score: 0.82},
	}
	fake := &ragFakeSvc{results: results}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "hello world", "k": 3}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}

	var resp ragSearchResp
	decodeBody(t, w, &resp)
	if len(resp.Results) != 2 {
		t.Errorf("results: got %d, want 2", len(resp.Results))
	}
	if resp.Results[0].Chunk.ID != "doc-1#0" {
		t.Errorf("results[0].Chunk.ID: got %q, want %q", resp.Results[0].Chunk.ID, "doc-1#0")
	}
}

func TestRAGSearch_DefaultK(t *testing.T) {
	// k <= 0 → default 10; service should still be called
	fake := &ragFakeSvc{results: []domrag.Result{}}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "something"}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("default k: got %d, want 200", w.Code)
	}
}

func TestRAGSearch_EmptyQuery_400(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "", "k": 5}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("empty query: got %d, want 400", w.Code)
	}
}

func TestRAGSearch_BadJSON_400(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		rawBody(t, []byte(`{broken`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("bad JSON search: got %d, want 400", w.Code)
	}
}

func TestRAGSearch_ServiceError_500(t *testing.T) {
	fake := &ragFakeSvc{searchErr: errors.New("embedder down")}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "test", "k": 3}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("service error: got %d, want 500", w.Code)
	}
}

func TestRAGSearch_ErrEmptyText_400(t *testing.T) {
	// Service returning domrag.ErrEmptyText should map to 400.
	fake := &ragFakeSvc{searchErr: domrag.ErrEmptyText}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "something", "k": 1}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("ErrEmptyText: got %d, want 400", w.Code)
	}
}

// ---------------------------------------------------------------------------
// POST /tools/rag.search — doc_class filter (CT-CHUNKER-2)
// ---------------------------------------------------------------------------

func TestRAGSearch_NoDocClass_PoolUnchanged(t *testing.T) {
	// Compat guard (AC2): omitting doc_class must pass k straight through,
	// byte-for-byte the pre-existing behavior — no pool widening.
	fake := &ragFakeSvc{results: []domrag.Result{}}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "hello", "k": 3}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if fake.searchedK != 3 {
		t.Errorf("searchedK: got %d, want 3 (unchanged pool)", fake.searchedK)
	}
}

func TestRAGSearch_DocClass_WidensPoolFiltersAndTruncates(t *testing.T) {
	results := []domrag.Result{
		{Chunk: domrag.Chunk{ID: "vault-1#0", Metadata: map[string]string{"doc_class": "kb"}}, Score: 0.9},
		{Chunk: domrag.Chunk{ID: "code-1#0", Metadata: map[string]string{"doc_class": "note"}}, Score: 0.85},
		{Chunk: domrag.Chunk{ID: "vault-2#0", Metadata: map[string]string{"doc_class": "kb"}}, Score: 0.8},
		{Chunk: domrag.Chunk{ID: "vault-3#0", Metadata: map[string]string{"doc_class": "kb"}}, Score: 0.75},
	}
	fake := &ragFakeSvc{results: results}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "hello", "k": 2, "doc_class": "kb"}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	// pool widened: k=2 -> min 50 (widenPoolForFilter)
	if fake.searchedK != 50 {
		t.Errorf("searchedK: got %d, want 50 (widened pool)", fake.searchedK)
	}

	var resp ragSearchResp
	decodeBody(t, w, &resp)
	if len(resp.Results) != 2 {
		t.Fatalf("results: got %d, want 2 (k=2, already filtered)", len(resp.Results))
	}
	for _, r := range resp.Results {
		if r.Chunk.Metadata["doc_class"] != "kb" {
			t.Errorf("result %s: doc_class = %q, want %q", r.Chunk.ID, r.Chunk.Metadata["doc_class"], "kb")
		}
	}
}

func TestRAGSearch_DocClass_NoMatches_EmptyResults(t *testing.T) {
	results := []domrag.Result{
		{Chunk: domrag.Chunk{ID: "code-1#0", Metadata: map[string]string{"doc_class": "note"}}, Score: 0.9},
	}
	fake := &ragFakeSvc{results: results}
	mux := ragMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.search",
		jsonBody(t, map[string]any{"query": "hello", "k": 5, "doc_class": "architecture"}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	var resp ragSearchResp
	decodeBody(t, w, &resp)
	if len(resp.Results) != 0 {
		t.Errorf("results: got %d, want 0 (no doc_class match)", len(resp.Results))
	}
}

// ---------------------------------------------------------------------------
// POST /tools/rag.index — chunks mode with topological metadata
// ---------------------------------------------------------------------------

func TestRAGIndex_ChunksMode_HappyPath(t *testing.T) {
	fake := &ragFakeSvc{}
	body := jsonBody(t, map[string]any{
		"chunks": []map[string]any{
			{
				"id":              "rag.Chunk#0",
				"doc_id":          "internal/domain/rag/rag.go",
				"index":           0,
				"text":            "type Chunk struct { ID string }",
				"entity_fqn":      "rag.Chunk",
				"kind":            "struct",
				"bounded_context": "rag",
				"called_by":       []string{"ragapp.pack", "ragapp.unpack"},
			},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/tools/rag.index", body)
	req.Header.Set("Content-Type", "application/json")
	ragMux(fake).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body)
	}
	if len(fake.indexedChunks) != 1 {
		t.Fatalf("expected 1 indexed chunk, got %d", len(fake.indexedChunks))
	}
	chunk := fake.indexedChunks[0]
	if chunk.EntityFQN != "rag.Chunk" {
		t.Errorf("EntityFQN: got %q, want %q", chunk.EntityFQN, "rag.Chunk")
	}
	if chunk.Kind != "struct" {
		t.Errorf("Kind: got %q, want %q", chunk.Kind, "struct")
	}
	if len(chunk.CalledBy) != 2 {
		t.Errorf("CalledBy: got %v, want 2 entries", chunk.CalledBy)
	}
}

func TestRAGIndex_ChunksMode_MissingText_400(t *testing.T) {
	fake := &ragFakeSvc{}
	body := jsonBody(t, map[string]any{
		"chunks": []map[string]any{
			{"id": "chunk-1", "text": ""},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/tools/rag.index", body)
	req.Header.Set("Content-Type", "application/json")
	ragMux(fake).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Local test helper
// ---------------------------------------------------------------------------

// rawBody wraps a raw byte slice in a *bytes.Reader — used to send
// intentionally malformed JSON bodies without going through json.Marshal.
func rawBody(_ *testing.T, b []byte) *bytes.Reader {
	return bytes.NewReader(b)
}
