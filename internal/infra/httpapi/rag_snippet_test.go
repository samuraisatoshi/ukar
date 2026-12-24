package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// stubTopologyRAGSvc returns a pre-configured chunk with topology fields
// when searched by filename.
type stubTopologyRAGSvc struct {
	chunks []domrag.Result
}

func (s *stubTopologyRAGSvc) Index(_ context.Context, _ ...domrag.Document) error       { return nil }
func (s *stubTopologyRAGSvc) IndexChunks(_ context.Context, _ ...domrag.Chunk) error    { return nil }
func (s *stubTopologyRAGSvc) IndexOracle(_ context.Context, _ ...domrag.Document) error { return nil }
func (s *stubTopologyRAGSvc) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (s *stubTopologyRAGSvc) Search(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return s.chunks, nil
}
func (s *stubTopologyRAGSvc) IndexVault(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (s *stubTopologyRAGSvc) SearchVault(_ context.Context, _, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (s *stubTopologyRAGSvc) SearchByFile(_ context.Context, _, _, _ string, _ int) ([]domrag.Result, time.Time, bool, error) {
	return nil, time.Time{}, false, nil
}

func (s *stubTopologyRAGSvc) IndexContract(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (s *stubTopologyRAGSvc) SearchContract(_ context.Context, _, _ string, _ int, _ string) ([]domrag.Result, error) {
	return nil, nil
}

// snippetRoots confines a snippet read to one directory (rag.snippet fails closed without roots).
type snippetRoots struct{ dir string }

func (s snippetRoots) RootsForWorkspace(context.Context, string) ([]string, error) {
	return []string{s.dir}, nil
}

// postSnippet sends rag.snippet with the workspace header the handler now requires.
func postSnippet(baseURL string, body []byte) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, baseURL+"/tools/rag.snippet", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", "WS-TEST")
	return http.DefaultClient.Do(req)
}

func TestRagSnippetTopologyEndToEnd(t *testing.T) {
	// Write a temp Go file with known content.
	tmp, err := os.CreateTemp(t.TempDir(), "entity_*.go")
	if err != nil {
		t.Fatalf("create temp: %v", err)
	}
	content := "package sample\n\nfunc DoWork() {}\n"
	if _, err := tmp.WriteString(content); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	tmp.Close()
	path := tmp.Name()

	// Stub service returns a chunk whose source matches the temp file.
	svc := &stubTopologyRAGSvc{
		chunks: []domrag.Result{
			{
				Chunk: domrag.Chunk{
					ID:             path + "#DoWork",
					DocID:          path,
					Text:           content,
					Metadata:       map[string]string{"source": path},
					EntityFQN:      "sample.DoWork",
					Kind:           "func",
					BoundedContext: "sample",
					Calls:          []string{"fmt.Println"},
					CalledBy:       []string{"main.main"},
				},
				Score: 0.95,
			},
		},
	}

	mux := http.NewServeMux()
	httpapi.NewRAGSnippetHandlersWithTopology(svc).WithGroupRoots(snippetRoots{dir: filepath.Dir(path)}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body, _ := json.Marshal(map[string]any{
		"path":       path,
		"start_line": 3,
		"end_line":   3,
	})
	resp, err := postSnippet(srv.URL, body)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var result struct {
		Topology *struct {
			EntityFQN      string   `json:"entity_fqn"`
			Kind           string   `json:"kind"`
			BoundedContext string   `json:"bounded_context"`
			Calls          []string `json:"calls"`
			CalledBy       []string `json:"called_by"`
		} `json:"topology"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Topology == nil {
		t.Fatal("want topology populated, got nil")
	}
	if result.Topology.EntityFQN != "sample.DoWork" {
		t.Errorf("entity_fqn: want sample.DoWork, got %q", result.Topology.EntityFQN)
	}
	if result.Topology.Kind != "func" {
		t.Errorf("kind: want func, got %q", result.Topology.Kind)
	}
	if result.Topology.BoundedContext != "sample" {
		t.Errorf("bounded_context: want sample, got %q", result.Topology.BoundedContext)
	}
	if len(result.Topology.Calls) == 0 {
		t.Error("want calls non-empty")
	}
	if len(result.Topology.CalledBy) == 0 {
		t.Error("want called_by non-empty")
	}
}

func TestRagSnippetNoTopologyWithoutService(t *testing.T) {
	dir := t.TempDir()
	tmp, err := os.CreateTemp(dir, "plain_*.go")
	if err != nil {
		t.Fatalf("create temp: %v", err)
	}
	tmp.WriteString("package plain\n")
	tmp.Close()

	mux := http.NewServeMux()
	httpapi.NewRAGSnippetHandlers().WithGroupRoots(snippetRoots{dir: dir}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body, _ := json.Marshal(map[string]any{
		"path":       tmp.Name(),
		"start_line": 1,
		"end_line":   1,
	})
	resp, err := postSnippet(srv.URL, body)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := result["topology"]; ok {
		t.Error("want no topology field when svc is nil")
	}
}
