package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/guidefactory"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// guideFactoryRepoRoot resolves the repository root from this test's package
// directory (internal/infra/httpapi), mirroring guidefactory's own
// repoRoot(t) test helper — so GroundingCollector exercises the real,
// committed internal/infra/httpapi and ukar-mcp/src/tools trees, never a
// fixture, and the e2e run genuinely grounds "tool-advisor".
func guideFactoryRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root, err := filepath.Abs(filepath.Join(wd, "..", "..", ".."))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	return root
}

// fakeGuideFactoryLLM implements inference.LocalInference for the
// oracle.guide-factory-* HTTP e2e tests (GF-T04) — returns a fixed markdown
// response, NEVER calling any real cloud/local backend.
type fakeGuideFactoryLLM struct {
	response string
}

var _ inference.LocalInference = (*fakeGuideFactoryLLM)(nil)

func (f *fakeGuideFactoryLLM) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return f.response, nil
}

// fakeGuideFactoryStore is an in-memory guidefactory.ReviewStore for the
// HTTP e2e tests — the real PgOracleGuideDraftRepo is exercised separately
// (this package has no Postgres dependency in its test suite, matching
// oracle_consult_test.go's own fakes-only convention).
type fakeGuideFactoryStore struct {
	mu    sync.Mutex
	items map[string]guidefactory.ReviewItem
}

func newFakeGuideFactoryStore() *fakeGuideFactoryStore {
	return &fakeGuideFactoryStore{items: map[string]guidefactory.ReviewItem{}}
}

func (s *fakeGuideFactoryStore) Save(_ context.Context, item guidefactory.ReviewItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[item.ID] = item
	return nil
}

func (s *fakeGuideFactoryStore) Get(_ context.Context, id string) (guidefactory.ReviewItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		return guidefactory.ReviewItem{}, fmt.Errorf("fake store: not found: %s", id)
	}
	return item, nil
}

func (s *fakeGuideFactoryStore) UpdateStatus(_ context.Context, id string, status guidefactory.ReviewStatus, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		return fmt.Errorf("fake store: not found: %s", id)
	}
	item.Status = status
	item.RejectReason = reason
	s.items[id] = item
	return nil
}

func (s *fakeGuideFactoryStore) ListByStatus(_ context.Context, status guidefactory.ReviewStatus) ([]guidefactory.ReviewItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []guidefactory.ReviewItem
	for _, item := range s.items {
		if item.Status == status {
			out = append(out, item)
		}
	}
	return out, nil
}

// passingGuideMarkdown carries all 5 canonical chunk_type sections
// (overview, -parameters, -example, -errors, -antipatterns) for tool-name
// "tool-advisor" — lints Passed via the real OracleChunker.
const passingGuideMarkdown = `title: "tool-advisor — fixture de teste GF-T04"
namespace: oracle
domain: tools
tags: [test]
related_tools: []
search_phrases:
  - fixture de teste

## tool-advisor
Overview de teste gerado pelo fakeGuideFactoryLLM.

## tool-advisor-parameters
Parametros de teste.

## tool-advisor-example
Exemplo de teste.

## tool-advisor-errors
Erros de teste.

## tool-advisor-antipatterns
Antipatterns de teste.
`

// failingGuideMarkdown carries ONLY the overview section — lints Passed=false
// (missing -parameters/-example/-errors/-antipatterns) via the real
// OracleChunker, exercising the ErrLintFailed approve-rejection path.
const failingGuideMarkdown = `## tool-advisor
Overview de teste, sem nenhuma das secoes obrigatorias restantes.
`

// newGuideFactoryTestServer wires GuideFactoryHandlers against a REAL
// GroundingCollector (repo tree), a REAL OracleChunker, a fake LLM pinned to
// llmResponse, and a fake in-memory ReviewStore — the same composition
// register_guidefactory.go wires in production, minus Postgres/Ollama.
func newGuideFactoryTestServer(t *testing.T, llmResponse string) *httptest.Server {
	t.Helper()
	root := guideFactoryRepoRoot(t)
	collector := guidefactory.NewGroundingCollector(
		filepath.Join(root, "internal", "infra", "httpapi"),
		filepath.Join(root, "ukar-mcp", "src", "tools"),
	)
	generator := guidefactory.NewDraftGenerator(&fakeGuideFactoryLLM{response: llmResponse}, "fake-model")
	queue := guidefactory.NewReviewQueue(newFakeGuideFactoryStore(), chunker.NewOracleChunker())
	pipeline := guidefactory.NewPipeline(collector, generator, queue)

	mux := http.NewServeMux()
	httpapi.NewGuideFactoryHandlers(pipeline, queue).Register(mux)
	return httptest.NewServer(mux)
}

type guideFactoryItemOut struct {
	ID         string   `json:"id"`
	ToolName   string   `json:"tool_name"`
	Status     string   `json:"status"`
	LintPassed bool     `json:"lint_passed"`
	LintIssues []string `json:"lint_issues"`
}

type guideFactoryListOut struct {
	Items []guideFactoryItemOut `json:"items"`
}

func postGuideFactory(t *testing.T, srv *httptest.Server, path, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	return resp
}

// runGuideFactory POSTs oracle.guide-factory-run for toolName and returns the
// created ReviewItem's id, failing the test on any non-201 response.
func runGuideFactory(t *testing.T, srv *httptest.Server, toolName string) guideFactoryItemOut {
	t.Helper()
	resp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-run", fmt.Sprintf(`{"tool_name":%q}`, toolName))
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("run %q: status=%d, want 201, body=%s", toolName, resp.StatusCode, body)
	}
	var out guideFactoryItemOut
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode run response: %v (body=%s)", err, body)
	}
	return out
}

// TestGuideFactoryRun_CreatesPendingReviewItem is fixture 1 (GF-T04): running
// the pipeline for the real, grounded tool "tool-advisor" enqueues a
// pending_review item with lint_passed=true for well-formed markdown.
func TestGuideFactoryRun_CreatesPendingReviewItem(t *testing.T) {
	srv := newGuideFactoryTestServer(t, passingGuideMarkdown)
	defer srv.Close()

	out := runGuideFactory(t, srv, "tool-advisor")
	if out.ID == "" {
		t.Fatalf("expected non-empty id, got %+v", out)
	}
	if out.Status != string(guidefactory.StatusPendingReview) {
		t.Fatalf("status=%q, want %q", out.Status, guidefactory.StatusPendingReview)
	}
	if !out.LintPassed {
		t.Fatalf("expected lint_passed=true, got %+v", out)
	}
}

// TestGuideFactoryRun_UnknownTool_ReturnsNoGroundingError is fixture 1b:
// a tool with no locatable Go/TS source returns 422 (ErrNoGrounding), not a
// 500 — the pipeline refuses to fabricate a draft.
func TestGuideFactoryRun_UnknownTool_ReturnsNoGroundingError(t *testing.T) {
	srv := newGuideFactoryTestServer(t, passingGuideMarkdown)
	defer srv.Close()

	resp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-run", `{"tool_name":"totally-fake-tool-xyz"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d, want 422, body=%s", resp.StatusCode, body)
	}
}

// TestGuideFactoryApprove_LintPassed_Succeeds is fixture 2 (GF-T04): approve
// on a well-formed (lint-passed) item transitions it to approved.
func TestGuideFactoryApprove_LintPassed_Succeeds(t *testing.T) {
	srv := newGuideFactoryTestServer(t, passingGuideMarkdown)
	defer srv.Close()

	item := runGuideFactory(t, srv, "tool-advisor")

	resp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-approve", fmt.Sprintf(`{"id":%q}`, item.ID))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d, want 200, body=%s", resp.StatusCode, body)
	}
}

// TestGuideFactoryApprove_LintFailed_ReturnsConflict is fixture 3 (GF-T04):
// approve on a lint-failed item is refused (409, ErrLintFailed) — a broken
// guide must be regenerated/corrected, never approved as-is.
func TestGuideFactoryApprove_LintFailed_ReturnsConflict(t *testing.T) {
	srv := newGuideFactoryTestServer(t, failingGuideMarkdown)
	defer srv.Close()

	item := runGuideFactory(t, srv, "tool-advisor")
	if item.LintPassed {
		t.Fatalf("expected lint_passed=false for the failing fixture, got %+v", item)
	}

	resp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-approve", fmt.Sprintf(`{"id":%q}`, item.ID))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d, want 409, body=%s", resp.StatusCode, body)
	}
}

// TestGuideFactoryReject_AlwaysSucceeds is fixture 4 (GF-T04): reject works
// regardless of lint outcome — a reviewer can reject correct-format content
// that is simply wrong.
func TestGuideFactoryReject_AlwaysSucceeds(t *testing.T) {
	srv := newGuideFactoryTestServer(t, failingGuideMarkdown)
	defer srv.Close()

	item := runGuideFactory(t, srv, "tool-advisor")

	resp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-reject", fmt.Sprintf(`{"id":%q,"reason":"nao ficou bom"}`, item.ID))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d, want 200, body=%s", resp.StatusCode, body)
	}
}

// TestGuideFactoryList_FiltersByStatus is fixture 5 (GF-T04): list only
// returns items currently in the requested status.
func TestGuideFactoryList_FiltersByStatus(t *testing.T) {
	srv := newGuideFactoryTestServer(t, passingGuideMarkdown)
	defer srv.Close()

	pending := runGuideFactory(t, srv, "tool-advisor")
	approved := runGuideFactory(t, srv, "tool-advisor")
	approveResp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-approve", fmt.Sprintf(`{"id":%q}`, approved.ID))
	approveResp.Body.Close()

	pendingResp, err := http.Get(srv.URL + "/tools/oracle.guide-factory-list?status=pending_review")
	if err != nil {
		t.Fatalf("get pending list: %v", err)
	}
	defer pendingResp.Body.Close()
	var pendingOut guideFactoryListOut
	if err := json.NewDecoder(pendingResp.Body).Decode(&pendingOut); err != nil {
		t.Fatalf("decode pending list: %v", err)
	}
	foundPending, leakedApproved := false, false
	for _, it := range pendingOut.Items {
		if it.ID == pending.ID {
			foundPending = true
		}
		if it.ID == approved.ID {
			leakedApproved = true
		}
	}
	if !foundPending {
		t.Fatalf("expected pending item %q in pending_review list, got %+v", pending.ID, pendingOut.Items)
	}
	if leakedApproved {
		t.Fatalf("approved item %q leaked into pending_review list: %+v", approved.ID, pendingOut.Items)
	}

	approvedListResp, err := http.Get(srv.URL + "/tools/oracle.guide-factory-list?status=approved")
	if err != nil {
		t.Fatalf("get approved list: %v", err)
	}
	defer approvedListResp.Body.Close()
	var approvedOut guideFactoryListOut
	if err := json.NewDecoder(approvedListResp.Body).Decode(&approvedOut); err != nil {
		t.Fatalf("decode approved list: %v", err)
	}
	foundApproved := false
	for _, it := range approvedOut.Items {
		if it.ID == approved.ID {
			foundApproved = true
		}
	}
	if !foundApproved {
		t.Fatalf("expected approved item %q in approved list, got %+v", approved.ID, approvedOut.Items)
	}
}

// TestGuideFactoryBatch_AggregatesSuccessAndErrors runs batch over one real
// (grounded) tool and one fictitious tool, verifying the summary aggregates
// both outcomes instead of failing the whole batch on the first error.
func TestGuideFactoryBatch_AggregatesSuccessAndErrors(t *testing.T) {
	srv := newGuideFactoryTestServer(t, passingGuideMarkdown)
	defer srv.Close()

	resp := postGuideFactory(t, srv, "/tools/oracle.guide-factory-batch", `{"tool_names":["tool-advisor","totally-fake-tool-xyz"]}`)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200, body=%s", resp.StatusCode, body)
	}
	var out struct {
		Processed int `json:"processed"`
		Enqueued  int `json:"enqueued"`
		Errors    []struct {
			ToolName string `json:"tool_name"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode batch response: %v (body=%s)", err, body)
	}
	if out.Processed != 2 || out.Enqueued != 1 || len(out.Errors) != 1 {
		t.Fatalf("unexpected batch summary: %+v", out)
	}
	if out.Errors[0].ToolName != "totally-fake-tool-xyz" {
		t.Fatalf("expected error for totally-fake-tool-xyz, got %+v", out.Errors)
	}
}

