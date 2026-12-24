package raghttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

func ragContractMux(svc RAGService) *http.ServeMux {
	mux := http.NewServeMux()
	NewRagContractHandlers(svc).Register(mux)
	return mux
}

func TestRagContractIndex_HappyPath(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragContractMux(fake)

	body, _ := json.Marshal(ragContractIndexReq{
		OwnerWorkspaceID: "acme-api",
		Documents:        []domrag.Document{{ID: "contracts/menu-api.md", Text: "## Descrição\n\ntext"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-index", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if fake.indexedContractOwner != "acme-api" {
		t.Fatalf("IndexContract called with owner=%q, want acme-api", fake.indexedContractOwner)
	}
	if len(fake.indexedContractDocs) != 1 {
		t.Fatalf("got %d indexed docs, want 1", len(fake.indexedContractDocs))
	}
}

func TestRagContractIndex_MissingOwnerWorkspaceID_400(t *testing.T) {
	mux := ragContractMux(&ragFakeSvc{})
	body, _ := json.Marshal(ragContractIndexReq{Documents: []domrag.Document{{ID: "c1", Text: "x"}}})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-index", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
}

func TestRagContractIndex_EmptyDocuments_400(t *testing.T) {
	mux := ragContractMux(&ragFakeSvc{})
	body, _ := json.Marshal(ragContractIndexReq{OwnerWorkspaceID: "acme-api"})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-index", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
}

func TestRagContractIndex_ServiceError_500(t *testing.T) {
	fake := &ragFakeSvc{indexErr: errors.New("boom")}
	mux := ragContractMux(fake)
	body, _ := json.Marshal(ragContractIndexReq{
		OwnerWorkspaceID: "acme-api",
		Documents:        []domrag.Document{{ID: "c1", Text: "x"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-index", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body = %s", w.Code, w.Body.String())
	}
}

func TestRagContractSearch_HappyPath(t *testing.T) {
	fake := &ragFakeSvc{results: []domrag.Result{{Chunk: domrag.Chunk{ID: "c1#0"}, Score: 0.9}}}
	mux := ragContractMux(fake)

	body, _ := json.Marshal(ragContractSearchReq{OwnerWorkspaceID: "acme-api", Query: "cardápio", ContractID: "c1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-search", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if fake.searchedContractOwner != "acme-api" || fake.searchedContractID != "c1" {
		t.Fatalf("SearchContract called with owner=%q contractID=%q, want acme-api/c1", fake.searchedContractOwner, fake.searchedContractID)
	}
	var resp map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := resp["results"]; !ok {
		t.Fatalf("response missing results key: %s", w.Body.String())
	}
}

func TestRagContractSearch_MissingOwnerWorkspaceID_400(t *testing.T) {
	mux := ragContractMux(&ragFakeSvc{})
	body, _ := json.Marshal(ragContractSearchReq{Query: "cardápio"})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-search", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
}

func TestRagContractSearch_MissingQuery_400(t *testing.T) {
	mux := ragContractMux(&ragFakeSvc{})
	body, _ := json.Marshal(ragContractSearchReq{OwnerWorkspaceID: "acme-api"})
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-search", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
}

func TestRagContractSearch_DefaultTopK(t *testing.T) {
	fake := &ragFakeSvc{}
	mux := ragContractMux(fake)
	body, _ := json.Marshal(ragContractSearchReq{OwnerWorkspaceID: "acme-api", Query: "x"}) // TopK omitted
	req := httptest.NewRequest(http.MethodPost, "/tools/rag.contract-search", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
}
