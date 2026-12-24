package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	agentopsdom "github.com/samuraisatoshi/ukar/internal/domain/agentops"
	handoffdom "github.com/samuraisatoshi/ukar/internal/domain/handoff"
	pipelinedom "github.com/samuraisatoshi/ukar/internal/domain/pipeline"
	agentopsinfra "github.com/samuraisatoshi/ukar/internal/infra/agentops"
	handoffinfra "github.com/samuraisatoshi/ukar/internal/infra/handoff"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	pipelineinfra "github.com/samuraisatoshi/ukar/internal/infra/pipeline"
)

// buildSmokeServer registers all 47 EP-018 endpoints on a test server.
// File-based handlers receive a temp dir; in-memory handlers have no deps.
func buildSmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	tmp := t.TempDir()

	// Handoff
	handoffRepo, err := handoffinfra.NewFilesystemRepository(tmp)
	if err != nil {
		t.Fatalf("handoff repo: %v", err)
	}
	handoffH := httpapi.NewHandoffHandlers(handoffdom.NewService(handoffRepo), "")

	// LSP (stateless)
	lspH := httpapi.NewLspHandlers()

	// Agentops
	agentopsH := httpapi.NewAgentopsHandlers(
		agentopsdom.NewSmalltalkService(agentopsinfra.NewMemoryRepository()),
	)

	// Pipeline
	pipelineH := httpapi.NewPipelineHandlers(
		pipelinedom.NewService(pipelineinfra.NewStubRepository()),
	)

	// Gradle (temp dir as basePath)
	gradleH := httpapi.NewGradleHandlers(tmp)

	// FileFormat JYT + XP (need FILE_BASE_PATH — set via env for httptest)
	t.Setenv("FILE_BASE_PATH", tmp)
	fileJYT := httpapi.NewFileFormatJYTHandlers()
	fileXP := httpapi.NewFileFormatXPHandlers()

	mux := http.NewServeMux()
	handoffH.Register(mux)
	lspH.Register(mux)
	agentopsH.Register(mux)
	pipelineH.Register(mux)
	gradleH.Register(mux)
	fileJYT.Register(mux)
	fileXP.Register(mux)

	return httptest.NewServer(mux)
}

// smokePost sends a POST with an empty JSON body and asserts not-500.
func smokePost(t *testing.T, baseURL, path string) {
	t.Helper()
	resp, err := http.Post(baseURL+path, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Errorf("POST %s: request failed: %v", path, err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusInternalServerError {
		t.Errorf("POST %s: got 500 (want 200 or 4xx)", path)
	}
}

// TestEP018SmokeAllEndpoints verifies all 47 new endpoints return non-500.
// Empty-body requests are valid: handlers return 400 for missing required fields,
// which is the correct non-panic behaviour.
func TestEP018SmokeAllEndpoints(t *testing.T) {
	srv := buildSmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// handoff (2)
		"/tools/handoff.generate",
		"/tools/handoff.resume",
		// lsp (4)
		"/tools/lsp.document-symbols",
		"/tools/lsp.find-references",
		"/tools/lsp.goto-definition",
		"/tools/lsp.workspace-symbols",
		// agentops (3)
		"/tools/agent.think",
		"/tools/agent.smalltalk-toggle",
		"/tools/agent.smalltalk-stats",
		// pipeline (6)
		"/tools/pipeline.activate",
		"/tools/pipeline.cancel",
		"/tools/pipeline.init",
		"/tools/pipeline.query",
		"/tools/pipeline.retry",
		"/tools/pipeline.version-bump",
		// gradle (5)
		"/tools/gradle.get",
		"/tools/gradle.set",
		"/tools/gradle.search",
		"/tools/gradle.list-deps",
		"/tools/gradle.schema",
		// fileformat json (4)
		"/tools/json.array-push",
		"/tools/json.delete-key",
		"/tools/json.list-keys",
		"/tools/json.schema",
		// fileformat yaml (5)
		"/tools/yaml.add-comment",
		"/tools/yaml.delete-key",
		"/tools/yaml.list-keys",
		"/tools/yaml.schema",
		"/tools/yaml.search",
		// fileformat toml (6)
		"/tools/toml.get",
		"/tools/toml.set",
		"/tools/toml.delete-key",
		"/tools/toml.list-keys",
		"/tools/toml.schema",
		"/tools/toml.search",
		// fileformat xml (6)
		"/tools/xml.get",
		"/tools/xml.set",
		"/tools/xml.delete-key",
		"/tools/xml.list-keys",
		"/tools/xml.schema",
		"/tools/xml.search",
		// fileformat plist (6)
		"/tools/plist.get",
		"/tools/plist.set",
		"/tools/plist.delete-key",
		"/tools/plist.list-keys",
		"/tools/plist.schema",
		"/tools/plist.search",
	}

	if len(endpoints) != 47 {
		t.Fatalf("endpoint count: want 47, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
