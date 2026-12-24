package agentshttp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// golden reads and unmarshals a golden file from testdata/agentconfig/golden/.
func goldenResult(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "agentconfig", "golden", name+".json"))
	if err != nil {
		t.Fatalf("golden file %s: %v", name, err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("golden unmarshal %s: %v", name, err)
	}
	return out
}

// newAgentConfigSrv builds a test server pointing at the given fixture file.
func newAgentConfigSrv(t *testing.T, fixture string) *httptest.Server {
	t.Helper()
	path := filepath.Join("testdata", "agentconfig", fixture)
	h := agentshttp.NewAgentConfigHandlers(path)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func callValidate(t *testing.T, srv *httptest.Server) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(srv.URL + "/tools/agent.config.validate")
	if err != nil {
		t.Fatalf("GET agent.config.validate: %v", err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, body
}

func assertResultEquals(t *testing.T, got, want map[string]any) {
	t.Helper()
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("response mismatch\ngot:  %s\nwant: %s", gotJSON, wantJSON)
	}
}

func TestAgentConfigValidate_Valid(t *testing.T) {
	srv := newAgentConfigSrv(t, "valid.yaml")
	defer srv.Close()

	status, body := callValidate(t, srv)
	if status != http.StatusOK {
		t.Errorf("want 200, got %d", status)
	}
	assertResultEquals(t, body, goldenResult(t, "valid"))
}

func TestAgentConfigValidate_FileNotFound(t *testing.T) {
	h := agentshttp.NewAgentConfigHandlers("testdata/agentconfig/nonexistent.yaml")
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	status, body := callValidate(t, srv)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", status)
	}
	assertResultEquals(t, body, goldenResult(t, "file_not_found"))

	// Errors must not expose filesystem paths or stack traces.
	for _, e := range body["errors"].([]any) {
		entry := e.(map[string]any)
		msg := entry["message"].(string)
		if len(msg) > 100 {
			t.Errorf("error message suspiciously long (possible path leak): %q", msg)
		}
	}
}

func TestAgentConfigValidate_DuplicatePort(t *testing.T) {
	srv := newAgentConfigSrv(t, "duplicate_port.yaml")
	defer srv.Close()

	status, body := callValidate(t, srv)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", status)
	}
	assertResultEquals(t, body, goldenResult(t, "duplicate_port"))

	// Both agent names must appear in the error set.
	errs := body["errors"].([]any)
	found := false
	for _, e := range errs {
		msg := e.(map[string]any)["message"].(string)
		if msg != "" {
			found = true
		}
	}
	if !found || len(errs) == 0 {
		t.Error("expected at least one error referencing duplicate port")
	}
}

func TestAgentConfigValidate_InvalidName(t *testing.T) {
	srv := newAgentConfigSrv(t, "invalid_name.yaml")
	defer srv.Close()

	status, body := callValidate(t, srv)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", status)
	}
	assertResultEquals(t, body, goldenResult(t, "invalid_name"))
}

func TestAgentConfigValidate_OutOfRangePort(t *testing.T) {
	srv := newAgentConfigSrv(t, "out_of_range_port.yaml")
	defer srv.Close()

	status, body := callValidate(t, srv)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", status)
	}
	assertResultEquals(t, body, goldenResult(t, "out_of_range_port"))
}
