package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
	"github.com/samuraisatoshi/ukar/internal/domain/pipeline"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── stubs ─────────────────────────────────────────────────────────────

type stubPipelineSvc26 struct{}

func (s *stubPipelineSvc26) Activate(_, _ string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{}, nil
}
func (s *stubPipelineSvc26) Cancel(_ string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{}, nil
}
func (s *stubPipelineSvc26) Query(_ string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{}, nil
}
func (s *stubPipelineSvc26) Retry(_ string) (pipeline.PipelineRun, error) {
	return pipeline.PipelineRun{}, nil
}
func (s *stubPipelineSvc26) Init(_, _ string) (pipeline.Pipeline, error) {
	return pipeline.Pipeline{}, nil
}
func (s *stubPipelineSvc26) BumpVersion(_, _ string) (pipeline.Pipeline, error) {
	return pipeline.Pipeline{}, nil
}

type stubHandoffSvc26 struct{}

func (s *stubHandoffSvc26) Generate(_, _, _ string) (handoff.GenerateResult, error) {
	return handoff.GenerateResult{}, nil
}
func (s *stubHandoffSvc26) LatestSummary(_ string) (handoff.LatestSummaryResult, error) {
	return handoff.LatestSummaryResult{}, nil
}
func (s *stubHandoffSvc26) Resume(_ string) (handoff.ResumeResult, error) {
	return handoff.ResumeResult{}, nil
}
func (s *stubHandoffSvc26) ResumeLatest(_ string) (handoff.ResumeResult, error) {
	return handoff.ResumeResult{}, nil
}

// ── server ────────────────────────────────────────────────────────────

func buildEP026SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// CD-206: gate handlers are stateless
	httpapi.NewGateHandlers().Register(mux)

	// CD-207/208: pipeline enrichments — all 400 before svc call on empty body
	httpapi.NewPipelineHandlers(&stubPipelineSvc26{}).Register(mux)

	// CD-209: LSP handlers are stateless
	httpapi.NewLspHandlers().Register(mux)

	// CD-210: handoff enrichment — 400 before svc call on empty body
	httpapi.NewHandoffHandlers(&stubHandoffSvc26{}, "").Register(mux)

	return httptest.NewServer(mux)
}

// TestEP026SmokeAllEndpoints verifies all 12 EP-026 endpoints return non-500.
func TestEP026SmokeAllEndpoints(t *testing.T) {
	srv := buildEP026SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// CD-206: gate domain (4 new)
		"/tools/gate.run",
		"/tools/gate.pass",
		"/tools/gate.fail",
		"/tools/gate.skip",
		// CD-207/208: pipeline enrichments
		"/tools/pipeline.init",
		"/tools/pipeline.query",
		"/tools/pipeline.cancel",
		"/tools/pipeline.retry",
		"/tools/pipeline.version-bump",
		// CD-209: LSP position-based enrichments
		"/tools/lsp.find-references",
		"/tools/lsp.goto-definition",
		// CD-210: handoff auto-collection
		"/tools/handoff.generate",
	}

	if len(endpoints) != 12 {
		t.Fatalf("endpoint count: want 12, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
