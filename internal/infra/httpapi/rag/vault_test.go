package raghttp

// vault_test.go — unit tests for RagVaultHandlers.handleSearch, focused on the
// doc_class post-filter added by CT-CHUNKER-2 (CD-VAULT-CHUNKER-DOCCLASS).
// Reuses ragFakeSvc (defined in rag_test.go, same package) since RagVaultHandlers
// depends on the same RAGService port.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

func vaultMux(svc RAGService) *http.ServeMux {
	mux := http.NewServeMux()
	NewRagVaultHandlers(svc, nil).Register(mux)
	return mux
}

// ---------------------------------------------------------------------------
// POST /tools/rag.vault-search
// ---------------------------------------------------------------------------

func TestRagVaultSearch_HappyPath(t *testing.T) {
	results := []domrag.Result{
		{Chunk: domrag.Chunk{ID: "vault-1#0", Text: "hello"}, Score: 0.95},
	}
	fake := &ragFakeSvc{results: results}
	mux := vaultMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.vault-search",
		jsonBody(t, map[string]any{"query": "hello", "top_k": 5}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
}

func TestRagVaultSearch_NoDocClass_PoolUnchanged(t *testing.T) {
	// Compat guard (AC2): omitting doc_class must pass top_k straight through,
	// byte-for-byte the pre-existing behavior — no pool widening.
	fake := &ragFakeSvc{results: []domrag.Result{}}
	mux := vaultMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.vault-search",
		jsonBody(t, map[string]any{"query": "hello", "top_k": 4}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	if fake.searchedVaultK != 4 {
		t.Errorf("searchedVaultK: got %d, want 4 (unchanged pool)", fake.searchedVaultK)
	}
}

func TestRagVaultSearch_DocClass_WidensPoolFiltersAndTruncates(t *testing.T) {
	results := []domrag.Result{
		{Chunk: domrag.Chunk{ID: "a#0", Metadata: map[string]string{"doc_class": "scope-doc"}}, Score: 0.9},
		{Chunk: domrag.Chunk{ID: "b#0", Metadata: map[string]string{"doc_class": "kb"}}, Score: 0.85},
		{Chunk: domrag.Chunk{ID: "c#0", Metadata: map[string]string{"doc_class": "scope-doc"}}, Score: 0.8},
		{Chunk: domrag.Chunk{ID: "d#0", Metadata: map[string]string{"doc_class": "scope-doc"}}, Score: 0.75},
	}
	fake := &ragFakeSvc{results: results}
	mux := vaultMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.vault-search",
		jsonBody(t, map[string]any{"query": "hello", "top_k": 2, "doc_class": "scope-doc"}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	// pool widened: top_k=2 -> min 50 (widenPoolForFilter)
	if fake.searchedVaultK != 50 {
		t.Errorf("searchedVaultK: got %d, want 50 (widened pool)", fake.searchedVaultK)
	}

	var resp struct {
		Results []domrag.Result `json:"results"`
	}
	decodeBody(t, w, &resp)
	if len(resp.Results) != 2 {
		t.Fatalf("results: got %d, want 2 (top_k=2, already filtered)", len(resp.Results))
	}
	for _, r := range resp.Results {
		if r.Chunk.Metadata["doc_class"] != "scope-doc" {
			t.Errorf("result %s: doc_class = %q, want %q", r.Chunk.ID, r.Chunk.Metadata["doc_class"], "scope-doc")
		}
	}
}

func TestRagVaultSearch_DocClass_NoMatches_EmptyResults(t *testing.T) {
	results := []domrag.Result{
		{Chunk: domrag.Chunk{ID: "a#0", Metadata: map[string]string{"doc_class": "note"}}, Score: 0.9},
	}
	fake := &ragFakeSvc{results: results}
	mux := vaultMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.vault-search",
		jsonBody(t, map[string]any{"query": "hello", "top_k": 5, "doc_class": "kb"}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (body: %s)", w.Code, w.Body)
	}
	var resp struct {
		Results []domrag.Result `json:"results"`
	}
	decodeBody(t, w, &resp)
	if len(resp.Results) != 0 {
		t.Errorf("results: got %d, want 0 (no doc_class match)", len(resp.Results))
	}
}

func TestRagVaultSearch_EmptyQuery_400(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := vaultMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.vault-search",
		jsonBody(t, map[string]any{"query": "", "top_k": 5}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("empty query: got %d, want 400", w.Code)
	}
}

func TestRagVaultSearch_ServiceError_500(t *testing.T) {
	fake := &ragFakeSvc{searchErr: errors.New("store unavailable")}
	mux := vaultMux(fake)

	req := httptest.NewRequest(http.MethodPost, "/tools/rag.vault-search",
		jsonBody(t, map[string]any{"query": "hello", "top_k": 5}))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("service error: got %d, want 500", w.Code)
	}
}

// TestClassifyReindexOutput_MarkerPresent_RunErrNil_Done covers the normal
// success path: completion marker present, subprocess exited cleanly.
func TestClassifyReindexOutput_MarkerPresent_RunErrNil_Done(t *testing.T) {
	out := []byte("vault-index: 5367 documents found\n  indexed 20/5367\nvault-index: 5367 documents indexed\n")
	status, indexed, errMsg := classifyReindexOutput(out, nil)
	if status != "done" {
		t.Errorf("status = %q, want done", status)
	}
	if indexed != 5367 {
		t.Errorf("indexed = %d, want 5367", indexed)
	}
	if errMsg != "" {
		t.Errorf("errMsg = %q, want empty", errMsg)
	}
}

// TestClassifyReindexOutput_MarkerPresent_RunErrNotNil_StillDone is the
// exact false-fail regression: CD-VAULT-REINDEX-EOF-DIAGNOSE reproduced this
// live — the subprocess printed the completion marker for all 5367/5367
// documents, then was SIGKILLed by the parent's exec.CommandContext timeout
// racing its own clean exit. Before this fix, runErr!=nil alone forced
// status="failed" and indexed=0 despite indexing having genuinely completed.
func TestClassifyReindexOutput_MarkerPresent_RunErrNotNil_StillDone(t *testing.T) {
	out := []byte("vault-index: 5367 documents found\n  indexed 5360/5367\nvault-index: 5367 documents indexed\n")
	status, indexed, errMsg := classifyReindexOutput(out, errors.New("signal: killed"))
	if status != "done" {
		t.Fatalf("status = %q, want done (marker present must win over a non-nil runErr)", status)
	}
	if indexed != 5367 {
		t.Errorf("indexed = %d, want 5367", indexed)
	}
	if errMsg == "" || !strings.Contains(errMsg, "signal: killed") {
		t.Errorf("errMsg = %q, want it to mention the underlying runErr for context", errMsg)
	}
}

// TestClassifyReindexOutput_MarkerAbsent_RunErrNotNil_Failed confirms a
// genuine failure (no marker, real error) is still reported as failed.
func TestClassifyReindexOutput_MarkerAbsent_RunErrNotNil_Failed(t *testing.T) {
	out := []byte("vault-index: 5367 documents found\nerror: index batch [0:20]: post rag.vault-index: EOF\nexit status 1\n")
	status, indexed, errMsg := classifyReindexOutput(out, errors.New("exit status 1"))
	if status != "failed" {
		t.Errorf("status = %q, want failed", status)
	}
	if indexed != 0 {
		t.Errorf("indexed = %d, want 0", indexed)
	}
	if errMsg == "" {
		t.Error("errMsg empty, want it to carry the underlying error")
	}
}

// TestClassifyReindexOutput_MarkerAbsent_RunErrNil_Failed covers the
// unexpected case where the process exits cleanly but somehow never printed
// the completion line — must still fail closed, not silently report done.
func TestClassifyReindexOutput_MarkerAbsent_RunErrNil_Failed(t *testing.T) {
	status, indexed, errMsg := classifyReindexOutput([]byte("vault-index: 5367 documents found\n"), nil)
	if status != "failed" {
		t.Errorf("status = %q, want failed", status)
	}
	if indexed != 0 {
		t.Errorf("indexed = %d, want 0", indexed)
	}
	if errMsg == "" {
		t.Error("errMsg empty, want a descriptive message")
	}
}
