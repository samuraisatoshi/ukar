package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	datahttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/data"
	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// ── stubs ──────────────────────────────────────────────────────────────

type stubRagSvc27 struct{}

func (s *stubRagSvc27) Index(_ context.Context, _ ...domrag.Document) error {
	return nil
}

func (s *stubRagSvc27) Search(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}

func (s *stubRagSvc27) IndexChunks(_ context.Context, _ ...domrag.Chunk) error    { return nil }
func (s *stubRagSvc27) IndexOracle(_ context.Context, _ ...domrag.Document) error { return nil }
func (s *stubRagSvc27) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}

// ── server ─────────────────────────────────────────────────────────────

func buildEP027SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	// CD-213: tool-advisor (RAGService-backed, stub returns empty results)
	httpapi.NewToolAdvisorHandlers(&stubRagSvc27{}).Register(mux)

	// CD-214: data csv query (pure filesystem, no deps)
	datahttp.NewDataCsvHandlers().Register(mux)

	// CD-215: workspace reset (nil wsRepo → fail-closed 403; non-500 satisfies smoke)
	wshttp.NewWorkspaceResetHandlers(nil).Register(mux)

	// CD-216: recovery mode (in-memory state)
	syshttp.NewRecoveryModeHandlers().Register(mux)

	return httptest.NewServer(mux)
}

// smokeGet sends a GET request and asserts not-500.
func smokeGet(t *testing.T, baseURL, path string) {
	t.Helper()
	resp, err := http.Get(baseURL + path) //nolint:noctx
	if err != nil {
		t.Errorf("GET %s: request failed: %v", path, err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusInternalServerError {
		t.Errorf("GET %s: got 500 (want 200 or 4xx)", path)
	}
}

// TestEP027SmokeAllEndpoints verifies all 7 EP-027 endpoints return non-500.
func TestEP027SmokeAllEndpoints(t *testing.T) {
	srv := buildEP027SmokeServer(t)
	defer srv.Close()

	postEndpoints := []string{
		// CD-213: tool-advisor
		"/tools/tool-advisor",
		// CD-214: data csv
		"/tools/data.csv-query",
		// CD-215: workspace reset (2 tools)
		"/tools/workspace.reset-with-backup",
		"/tools/workspace.reset-complete",
		// CD-216: recovery mode (activate + deactivate)
		"/tools/recovery-mode.activate",
		"/tools/recovery-mode.deactivate",
	}

	getEndpoints := []string{
		// CD-216: recovery mode status
		"/tools/recovery-mode.status",
	}

	total := len(postEndpoints) + len(getEndpoints)
	if total != 7 {
		t.Fatalf("endpoint count: want 7, got %d", total)
	}

	for _, ep := range postEndpoints {
		t.Run(ep, func(t *testing.T) {
			resp, err := http.Post(srv.URL+ep, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatalf("POST %s: %v", ep, err)
			}
			resp.Body.Close()
			if resp.StatusCode == http.StatusInternalServerError {
				t.Errorf("POST %s: got 500 (want 200 or 4xx)", ep)
			}
		})
	}

	for _, ep := range getEndpoints {
		t.Run(ep, func(t *testing.T) {
			smokeGet(t, srv.URL, ep)
		})
	}
}
