package vaulthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
)

// fakeHandoffSvc satisfies HandoffSvc with no-op implementations — these
// tests only exercise handoff.query, which is dispatched independently.
type fakeHandoffSvc struct{}

func (fakeHandoffSvc) Generate(string, string, string) (handoff.GenerateResult, error) {
	return handoff.GenerateResult{}, nil
}
func (fakeHandoffSvc) Resume(string) (handoff.ResumeResult, error) {
	return handoff.ResumeResult{}, nil
}
func (fakeHandoffSvc) ResumeLatest(string) (handoff.ResumeResult, error) {
	return handoff.ResumeResult{}, nil
}
func (fakeHandoffSvc) LatestSummary(string) (handoff.LatestSummaryResult, error) {
	return handoff.LatestSummaryResult{}, nil
}

type fakeQuerySvc struct {
	result handoff.QueryResult
	err    error
}

func (f fakeQuerySvc) Query(context.Context, string, string, string) (handoff.QueryResult, error) {
	return f.result, f.err
}

func TestHandleQuery_NotConfiguredReturns501(t *testing.T) {
	h := NewHandoffHandlers(fakeHandoffSvc{}, "WS1")
	mux := http.NewServeMux()
	h.Register(mux)

	body, _ := json.Marshal(map[string]any{"question": "o que aconteceu?"})
	req := httptest.NewRequest("POST", "/tools/handoff.query", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("want 501 when query service not configured, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleQuery_MissingQuestionReturns400(t *testing.T) {
	h := NewHandoffHandlers(fakeHandoffSvc{}, "WS1")
	h.SetQueryService(fakeQuerySvc{})
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/handoff.query", bytes.NewReader([]byte(`{"id":"H1"}`)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for missing question, got %d", rec.Code)
	}
}

func TestHandleQuery_HappyPathNeverEchoesFullContentField(t *testing.T) {
	h := NewHandoffHandlers(fakeHandoffSvc{}, "WS1")
	h.SetQueryService(fakeQuerySvc{result: handoff.QueryResult{
		HandoffID:   "H1",
		Question:    "o que aconteceu?",
		Chunks:      []handoff.QueryChunk{{Index: 0, Text: "trecho relevante", Score: 0.8}},
		TotalChunks: 40,
		Truncated:   true,
	}})
	mux := http.NewServeMux()
	h.Register(mux)

	body, _ := json.Marshal(map[string]any{"id": "H1", "question": "o que aconteceu?"})
	req := httptest.NewRequest("POST", "/tools/handoff.query", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"content"`) {
		t.Errorf("response must never contain a raw content field: %s", rec.Body.String())
	}
	var got handoff.QueryResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !got.Truncated || got.TotalChunks != 40 || len(got.Chunks) != 1 {
		t.Errorf("unexpected result shape: %+v", got)
	}
}

func TestHandleQuery_NotFoundReturns404(t *testing.T) {
	h := NewHandoffHandlers(fakeHandoffSvc{}, "WS1")
	h.SetQueryService(fakeQuerySvc{err: handoff.ErrNotFound})
	mux := http.NewServeMux()
	h.Register(mux)

	body, _ := json.Marshal(map[string]any{"id": "missing", "question": "q"})
	req := httptest.NewRequest("POST", "/tools/handoff.query", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
}
