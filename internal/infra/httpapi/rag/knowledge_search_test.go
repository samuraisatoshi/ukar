package raghttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

type fakeKnowledgeSearcher struct {
	got ragapp.KnowledgeSearchRequest
}

func (f *fakeKnowledgeSearcher) Search(_ context.Context, req ragapp.KnowledgeSearchRequest) (domrag.EvidenceSubgraph, error) {
	f.got = req
	if req.Query == "" {
		return domrag.EvidenceSubgraph{}, domrag.ErrEmptyText
	}
	if req.WorkspaceID == "" {
		return domrag.EvidenceSubgraph{}, ragapp.ErrWorkspaceRequired
	}
	return domrag.EvidenceSubgraph{
		WorkspaceID: req.WorkspaceID,
		Query:       req.Query,
		Nodes:       []domrag.EvidenceNode{{ID: "BR-1", Namespace: "ontology", Content: "Rule 1", TokenCount: 5}},
		TotalTokens: 5,
	}, nil
}

func TestKnowledgeSearchHandlers_Endpoint(t *testing.T) {
	fake := &fakeKnowledgeSearcher{}
	mux := http.NewServeMux()
	NewKnowledgeSearchHandlers(fake).Register(mux)

	// Empty query -> 400.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/knowledge.search", bytes.NewBufferString(`{"workspace_id":"ws-1","query":""}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	// Workspace resolved from X-Ukar-Workspace header -> 200.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/knowledge.search", bytes.NewBufferString(`{"query":"ledger","max_hops":2,"max_tokens":1200}`))
	req.Header.Set("X-Ukar-Workspace", "ws-hdr")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var got domrag.EvidenceSubgraph
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.WorkspaceID != "ws-hdr" || got.TotalTokens != 5 || fake.got.MaxHops != 2 || fake.got.MaxTokens != 1200 {
		t.Fatalf("unexpected response/request: got=%+v req=%+v", got, fake.got)
	}
}
