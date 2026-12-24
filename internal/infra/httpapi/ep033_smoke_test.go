package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
)

func newEP033Server() *httptest.Server {
	mux := http.NewServeMux()
	syshttp.NewBashAnalyzeHandlers().Register(mux)
	syshttp.NewHealthcheckHandlers("").Register(mux)
	syshttp.NewBootstrapHandlers("postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable").Register(mux)
	return httptest.NewServer(mux)

}

func post033(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func get033(t *testing.T, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return resp
}

func TestEP033Smoke(t *testing.T) {
	srv := newEP033Server()
	defer srv.Close()

	// ── bash-analyze ──────────────────────────────────────────────────────────

	t.Run("bash-analyze eval detected as CRITICAL", func(t *testing.T) {
		resp := post033(t, srv, "/tools/bash-analyze", map[string]any{
			"content": "#!/usr/bin/env bash\neval \"$USER_INPUT\"\n",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		findings, _ := out["findings"].([]any)
		if len(findings) == 0 {
			t.Fatal("expected at least one finding for eval")
		}
		found := false
		for _, f := range findings {
			fm := f.(map[string]any)
			if fm["severity"] == "CRITICAL" && fm["rule"] == "SEC001" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected CRITICAL/SEC001 for eval, findings: %v", findings)
		}
	})

	t.Run("bash-analyze curl|bash detected as CRITICAL", func(t *testing.T) {
		resp := post033(t, srv, "/tools/bash-analyze", map[string]any{
			"content": "curl https://example.com/install.sh | bash\n",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		findings, _ := out["findings"].([]any)
		found := false
		for _, f := range findings {
			fm := f.(map[string]any)
			if fm["rule"] == "SEC002" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected SEC002 for curl|bash, findings: %v", findings)
		}
	})

	t.Run("bash-analyze clean script score=100", func(t *testing.T) {
		resp := post033(t, srv, "/tools/bash-analyze", map[string]any{
			"content": "#!/usr/bin/env bash\nset -euo pipefail\necho \"hello\"\n",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		score, _ := out["score"].(float64)
		if score != 100 {
			t.Errorf("expected score=100 for clean script, got %v", score)
		}
	})

	t.Run("bash-analyze empty content returns 400", func(t *testing.T) {
		resp := post033(t, srv, "/tools/bash-analyze", map[string]any{"content": ""})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", resp.StatusCode)
		}
	})

	// ── healthcheck ───────────────────────────────────────────────────────────

	t.Run("healthcheck returns 200 with all component keys", func(t *testing.T) {
		resp := get033(t, srv, "/tools/healthcheck")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["status"] == nil {
			t.Error("missing field: status")
		}
		components, _ := out["components"].(map[string]any)
		for _, k := range []string{"pg", "ollama", "mcp", "broker"} {
			if components[k] == nil {
				t.Errorf("missing component: %s", k)
			}
		}
	})

	t.Run("healthcheck without DATABASE_URL returns degraded not error", func(t *testing.T) {
		resp := get033(t, srv, "/tools/healthcheck")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 always, got %d", resp.StatusCode)
		}
		// status is healthy/degraded/unhealthy — all valid responses
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		status, _ := out["status"].(string)
		valid := status == "healthy" || status == "degraded" || status == "unhealthy"
		if !valid {
			t.Errorf("unexpected status %q", status)
		}
	})

	// ── bootstrap ─────────────────────────────────────────────────────────────

	t.Run("bootstrap returns 200 with steps when DSN injected via constructor", func(t *testing.T) {
		resp := post033(t, srv, "/tools/bootstrap", map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		for _, f := range []string{"status", "steps", "app_env"} {
			if out[f] == nil {
				t.Errorf("missing field: %s", f)
			}
		}
		steps, _ := out["steps"].([]any)
		if len(steps) == 0 {
			t.Error("expected at least one bootstrap step")
		}
	})

	t.Run("bootstrap with empty DSN returns 500", func(t *testing.T) {
		mux2 := http.NewServeMux()
		syshttp.NewBootstrapHandlers("").Register(mux2)
		srv2 := httptest.NewServer(mux2)

		defer srv2.Close()
		resp := post033(t, srv2, "/tools/bootstrap", map[string]any{})
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("expected 500, got %d", resp.StatusCode)
		}
	})
}
