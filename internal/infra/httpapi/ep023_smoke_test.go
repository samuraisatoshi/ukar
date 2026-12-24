package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

type stubRagSvc23 struct{}

func (s *stubRagSvc23) Index(_ context.Context, _ ...domrag.Document) error { return nil }
func (s *stubRagSvc23) Search(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}

func (s *stubRagSvc23) IndexChunks(_ context.Context, _ ...domrag.Chunk) error    { return nil }
func (s *stubRagSvc23) IndexOracle(_ context.Context, _ ...domrag.Document) error { return nil }
func (s *stubRagSvc23) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (s *stubRagSvc23) IndexVault(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (s *stubRagSvc23) SearchVault(_ context.Context, _, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (s *stubRagSvc23) SearchByFile(_ context.Context, _, _, _ string, _ int) ([]domrag.Result, time.Time, bool, error) {
	return nil, time.Time{}, false, nil
}

func (s *stubRagSvc23) IndexContract(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (s *stubRagSvc23) SearchContract(_ context.Context, _, _ string, _ int, _ string) ([]domrag.Result, error) {
	return nil, nil
}

// buildEP023SmokeServer registers all 7 EP-023 endpoints on a test server.
func buildEP023SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	ragSvc := &stubRagSvc23{}
	httpapi.NewRAGHandlers(ragSvc).Register(mux)
	httpapi.NewRAGSnippetHandlers().Register(mux)
	httpapi.NewRAGMetadataHandlers(ragSvc).Register(mux)
	httpapi.NewRAGTopologyHandlers(ragSvc).Register(mux)
	wshttp.NewContextTodoHandlers(nil).Register(mux) // nil svc: validation fires before service call → 400
	return httptest.NewServer(mux)
}

// TestEP023SmokeAllEndpoints verifies all 7 EP-023 endpoints return non-500.
func TestEP023SmokeAllEndpoints(t *testing.T) {
	srv := buildEP023SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		"/tools/rag.index",
		"/tools/rag.snippet",
		"/tools/rag.metadata-search",
		"/tools/rag.infra-topology-index",
		"/tools/context.todo-add",
		"/tools/context.todo-complete",
		"/tools/context.todo-list",
	}

	if len(endpoints) != 7 {
		t.Fatalf("endpoint count: want 7, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
