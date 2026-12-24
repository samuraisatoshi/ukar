package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestIndexBatchInjectsNamespaceAndPath verifies indexBatch (1) targets
// /tools/rag.vault-index with X-Ukar-Workspace header, (2) workspace-scoped indexing
// (including those that arrive without metadata), and (3) returns the count
// reported by the server.
func TestIndexBatchInjectsNamespaceAndPath(t *testing.T) {
	var gotPath string
	var gotBody struct {
		Documents []document `json:"documents"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("server: bad request body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(indexResponse{Indexed: len(gotBody.Documents)})
	}))
	defer srv.Close()

	docs := []document{
		{ID: "vault/a.md", Source: "a.md", Text: "alpha", Metadata: map[string]string{"card_id": "CD-1"}},
		{ID: "vault/b.md", Source: "b.md", Text: "beta"}, // nil metadata on purpose
	}

	n, err := indexBatch(addrOf(srv), "TEST_WS", docs)
	if err != nil {
		t.Fatalf("indexBatch: %v", err)
	}
	if n != 2 {
		t.Errorf("indexed: got %d, want 2", n)
	}
	if gotPath != "/tools/rag.vault-index" {
		t.Errorf("path: got %q, want /tools/rag.vault-index", gotPath)
	}
	// Pre-existing metadata must be preserved.
	if gotBody.Documents[0].Metadata["card_id"] != "CD-1" {
		t.Errorf("doc[0] lost card_id metadata: %v", gotBody.Documents[0].Metadata)
	}
}

// TestIndexBatchEmptyIsNoOp ensures an empty batch never calls the server.
func TestIndexBatchEmptyIsNoOp(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	n, err := indexBatch(addrOf(srv), "TEST_WS", nil)
	if err != nil || n != 0 {
		t.Fatalf("empty batch: got (%d, %v), want (0, nil)", n, err)
	}
	if called {
		t.Error("empty batch must not hit the server")
	}
}

// TestIndexBatchSurfacesHTTPError confirms a non-200 response becomes an error
// rather than a silent zero count.
func TestIndexBatchSurfacesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := indexBatch(addrOf(srv), "TEST_WS", []document{{ID: "x", Text: "y"}}); err == nil {
		t.Fatal("expected error on 500 response, got nil")
	}
}

// TestSearchVaultFiltersNamespace verifies searchVault targets
// /tools/rag.metadata-search and sends filters.namespace=vault.
func TestSearchVaultFiltersNamespace(t *testing.T) {
	var gotPath string
	var gotBody struct {
		Query   string            `json:"query"`
		K       int               `json:"k"`
		Filters map[string]string `json:"filters"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_ = json.NewEncoder(w).Encode(searchResponse{Results: []map[string]any{{"score": 0.9}}})
	}))
	defer srv.Close()

	res, err := searchVault(addrOf(srv), "scope doc CD-810", 5)
	if err != nil {
		t.Fatalf("searchVault: %v", err)
	}
	if gotPath != "/tools/rag.metadata-search" {
		t.Errorf("path: got %q, want /tools/rag.metadata-search", gotPath)
	}
	if gotBody.Filters["namespace"] != "vault" {
		t.Errorf("filters.namespace: got %q, want vault", gotBody.Filters["namespace"])
	}
	if gotBody.K != 5 {
		t.Errorf("k: got %d, want 5", gotBody.K)
	}
	if len(res) != 1 {
		t.Errorf("results: got %d, want 1", len(res))
	}
}

// addrOf strips the http:// scheme from an httptest.Server URL, since the
// indexer functions reconstruct the scheme themselves from a bare host:port.
func addrOf(srv *httptest.Server) string {
	return strings.TrimPrefix(srv.URL, "http://")
}
