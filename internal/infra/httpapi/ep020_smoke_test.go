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

// stubRAGSvc20 is a no-op RAGService for EP-020 smoke tests.
type stubRAGSvc20 struct{}

func (s *stubRAGSvc20) Index(_ context.Context, _ ...domrag.Document) error {
	return nil
}

func (s *stubRAGSvc20) Search(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return []domrag.Result{}, nil
}

func (s *stubRAGSvc20) IndexChunks(_ context.Context, _ ...domrag.Chunk) error    { return nil }
func (s *stubRAGSvc20) IndexOracle(_ context.Context, _ ...domrag.Document) error { return nil }
func (s *stubRAGSvc20) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (s *stubRAGSvc20) IndexVault(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (s *stubRAGSvc20) SearchVault(_ context.Context, _, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (s *stubRAGSvc20) SearchByFile(_ context.Context, _, _, _ string, _ int) ([]domrag.Result, time.Time, bool, error) {
	return nil, time.Time{}, false, nil
}

func (s *stubRAGSvc20) IndexContract(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (s *stubRAGSvc20) SearchContract(_ context.Context, _, _ string, _ int, _ string) ([]domrag.Result, error) {
	return nil, nil
}

// buildEP020SmokeServer registers all 10 EP-020 endpoints on a test server.
func buildEP020SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	svc := &stubRAGSvc20{}
	mux := http.NewServeMux()
	wshttp.NewContextOwnershipHandlers().Register(mux)
	httpapi.NewContextRAGHandlers(svc, "").Register(mux)
	httpapi.NewRagOracleHandlers(svc).Register(mux)
	httpapi.NewRagLifecycleHandlers(svc).Register(mux)
	return httptest.NewServer(mux)
}

// TestEP020SmokeAllEndpoints verifies all 10 EP-020 endpoints return non-500.
func TestEP020SmokeAllEndpoints(t *testing.T) {
	srv := buildEP020SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// context-ownership (3)
		"/tools/context.ownership-claim",
		"/tools/context.ownership-release",
		"/tools/context.ownership-list",
		// context-rag (2)
		"/tools/context.rag-search",
		"/tools/context.rag-reindex",
		// rag-oracle (2)
		"/tools/rag.oracle-search",
		"/tools/rag.oracle-index",
		// rag-lifecycle (3)
		"/tools/rag.delete",
		"/tools/rag.update",
		"/tools/rag.status",
	}

	if len(endpoints) != 10 {
		t.Fatalf("endpoint count: want 10, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
