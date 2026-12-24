package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	appthink "github.com/samuraisatoshi/ukar/internal/app/reflexion"
	domain "github.com/samuraisatoshi/ukar/internal/domain/reflexion"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── mock ports ────────────────────────────────────────────────────────────────

type mockProducer struct {
	result *domain.ThinkResult
	err    error
}

func (m *mockProducer) Produce(_ context.Context, _ string, _ map[string]string, _ string) (*domain.ThinkResult, error) {
	return m.result, m.err
}

type mockReviewer struct {
	results []*domain.ReviewResult
	callN   int
}

func (m *mockReviewer) Review(_ context.Context, _ *domain.ThinkResult, _ string) (*domain.ReviewResult, error) {
	if m.callN >= len(m.results) {
		return m.results[len(m.results)-1], nil
	}
	r := m.results[m.callN]
	m.callN++
	return r, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func newThinkServer(producer domain.ProducerPort, reviewer domain.ReviewerPort) *httptest.Server {
	uc := appthink.NewThinkUseCases(producer, reviewer)
	h := httpapi.NewThinkHandlersWithUC(uc)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func postThink(t *testing.T, srv *httptest.Server, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+"/tools/reflexion", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("post reflexion: %v", err)
	}
	return resp
}

// ── tests ─────────────────────────────────────────────────────────────────────

func TestEP032SmokeThinkAboutIt(t *testing.T) {

	goodResult := &domain.ThinkResult{
		Analysis:        "PostgreSQL suits transactional workloads; events suit async decoupling.",
		Pros:            []string{"ACID guarantees", "simpler queries"},
		Cons:            []string{"service coupling", "schema migrations affect all consumers"},
		Recommendation:  "Use shared DB for strong consistency; events for async notifications.",
		ConfidenceScore: 0.85,
	}

	// 1. Valid question → 200 with required fields
	t.Run("valid question returns 200 with required fields", func(t *testing.T) {
		producer := &mockProducer{result: goodResult}
		reviewer := &mockReviewer{results: []*domain.ReviewResult{
			{Verdict: domain.VerdictAccept, RevisedConfidence: 0.88, CritiqueSummary: "solid analysis"},
		}}
		srv := newThinkServer(producer, reviewer)
		defer srv.Close()

		resp := postThink(t, srv, map[string]any{"question": "PostgreSQL vs event-driven?"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		for _, f := range []string{"analysis", "pros", "cons", "recommendation", "confidence_score", "cycles_run", "final_verdict"} {
			if out[f] == nil {
				t.Errorf("missing field %q in response", f)
			}
		}
		if out["final_verdict"] != "ACCEPT" {
			t.Errorf("expected ACCEPT, got %v", out["final_verdict"])
		}
	})

	// 2. Empty question → 400
	t.Run("empty question returns 400", func(t *testing.T) {
		producer := &mockProducer{result: goodResult}
		reviewer := &mockReviewer{results: []*domain.ReviewResult{{Verdict: domain.VerdictAccept}}}
		srv := newThinkServer(producer, reviewer)
		defer srv.Close()

		resp := postThink(t, srv, map[string]any{"question": ""})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", resp.StatusCode)
		}
	})

	// 3. max_cycles > 5 → 400
	t.Run("max_cycles above limit returns 400", func(t *testing.T) {
		producer := &mockProducer{result: goodResult}
		reviewer := &mockReviewer{results: []*domain.ReviewResult{{Verdict: domain.VerdictAccept}}}
		srv := newThinkServer(producer, reviewer)
		defer srv.Close()

		resp := postThink(t, srv, map[string]any{"question": "test", "max_cycles": 6})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", resp.StatusCode)
		}
	})

	// 4. max_cycles negative → 400
	t.Run("max_cycles negative returns 400", func(t *testing.T) {
		producer := &mockProducer{result: goodResult}
		reviewer := &mockReviewer{results: []*domain.ReviewResult{{Verdict: domain.VerdictAccept}}}
		srv := newThinkServer(producer, reviewer)
		defer srv.Close()

		resp := postThink(t, srv, map[string]any{"question": "test", "max_cycles": -1})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", resp.StatusCode)
		}
	})

	// 5. Reviewer always REVISE → cycles_run == max_cycles
	t.Run("reviewer always REVISE runs max_cycles", func(t *testing.T) {
		producer := &mockProducer{result: goodResult}
		reviseResult := &domain.ReviewResult{
			Verdict: domain.VerdictRevise, RevisedConfidence: 0.5,
			CritiqueSummary: "needs more depth",
		}
		reviewer := &mockReviewer{results: []*domain.ReviewResult{reviseResult, reviseResult, reviseResult, reviseResult, reviseResult}}
		srv := newThinkServer(producer, reviewer)
		defer srv.Close()

		resp := postThink(t, srv, map[string]any{"question": "test", "max_cycles": 2})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		cyclesRun, _ := out["cycles_run"].(float64)
		if int(cyclesRun) != 2 {
			t.Errorf("expected cycles_run=2, got %v", cyclesRun)
		}
	})

	// 6. Reviewer ACCEPT on cycle 1 → cycles_run == 1
	t.Run("reviewer ACCEPT on cycle 1 returns cycles_run=1", func(t *testing.T) {
		producer := &mockProducer{result: goodResult}
		reviewer := &mockReviewer{results: []*domain.ReviewResult{
			{Verdict: domain.VerdictAccept, RevisedConfidence: 0.9, CritiqueSummary: "excellent"},
		}}
		srv := newThinkServer(producer, reviewer)
		defer srv.Close()

		resp := postThink(t, srv, map[string]any{"question": "test", "max_cycles": 3})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		cyclesRun, _ := out["cycles_run"].(float64)
		if int(cyclesRun) != 1 {
			t.Errorf("expected cycles_run=1, got %v", cyclesRun)
		}
		if out["final_verdict"] != "ACCEPT" {
			t.Errorf("expected ACCEPT, got %v", out["final_verdict"])
		}
	})
}
