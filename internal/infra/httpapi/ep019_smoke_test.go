package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// buildEP019SmokeServer registers all 11 EP-019 endpoints on a test server.
func buildEP019SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("FILE_BASE_PATH", tmp)
	t.Setenv("REPO_ROOT", tmp)

	mux := http.NewServeMux()
	httpapi.NewFileManagerReadHandlers().Register(mux)
	httpapi.NewFileManagerWriteHandlers().Register(mux)
	wshttp.NewWorktreeHandlers(nil, nil).Register(mux)

	return httptest.NewServer(mux)
}

// TestEP019SmokeAllEndpoints verifies all 11 new endpoints return non-500.
func TestEP019SmokeAllEndpoints(t *testing.T) {
	srv := buildEP019SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// file-manager read (4)
		"/tools/file.read",
		"/tools/file.read-section",
		"/tools/file.search",
		"/tools/file.info",
		// file-manager write/edit (6)
		"/tools/file.edit-lines",
		"/tools/file.edit-symbol",
		"/tools/file.append-section",
		"/tools/file.add-heading",
		"/tools/file.write-section",
		"/tools/file.add-bullet",
		// worktree (1)
		"/tools/worktree.manage",
	}

	if len(endpoints) != 11 {
		t.Fatalf("endpoint count: want 11, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
