//go:build smoke

package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── helpers ───────────────────────────────────────────────────────────────────

func newDataSmokeSrv(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("FILE_BASE_PATH", base)
	h := httpapi.NewDataYAMLJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), base
}

func d036Post(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func d036Decode(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatalf("decode: %v", err)
	}
}

// ── TestDataTools036 ──────────────────────────────────────────────────────────

func TestDataTools036(t *testing.T) {
	srv, base := newDataSmokeSrv(t)
	defer srv.Close()

	// F1 — data-yaml-set + data-yaml-get roundtrip (flat key)
	t.Run("F1-yaml-roundtrip-flat", func(t *testing.T) {
		fp := "config.yaml"
		if err := os.WriteFile(filepath.Join(base, fp), []byte("existing: yes\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		resp := d036Post(t, srv, "/tools/data-yaml-set", map[string]string{
			"file_path": fp, "key": "host", "value": "localhost",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("set: expected 200, got %d", resp.StatusCode)
		}
		resp.Body.Close()

		var got struct {
			Value  *string `json:"value"`
			Masked bool    `json:"masked"`
		}
		resp2 := d036Post(t, srv, "/tools/data-yaml-get", map[string]string{
			"file_path": fp, "key": "host",
		})
		d036Decode(t, resp2, &got)
		if resp2.StatusCode != http.StatusOK {
			t.Fatalf("get: expected 200, got %d", resp2.StatusCode)
		}
		if got.Value == nil || *got.Value != "localhost" {
			t.Fatalf("expected 'localhost', got %v", got.Value)
		}
		if got.Masked {
			t.Fatal("'host' key should not be masked")
		}
	})

	// F2 — data-json-set + data-json-get roundtrip (dotPath)
	t.Run("F2-json-roundtrip-dotpath", func(t *testing.T) {
		fp := "app.json"
		if err := os.WriteFile(filepath.Join(base, fp), []byte(`{"db":{"port":"5432"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		resp := d036Post(t, srv, "/tools/data-json-set", map[string]string{
			"file_path": fp, "key": "db.port", "value": "9090",
		})
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			t.Fatalf("set: expected 200, got %d", resp.StatusCode)
		}
		resp.Body.Close()

		var got struct{ Value *string `json:"value"` }
		resp2 := d036Post(t, srv, "/tools/data-json-get", map[string]string{
			"file_path": fp, "key": "db.port",
		})
		d036Decode(t, resp2, &got)
		if got.Value == nil || *got.Value != "9090" {
			t.Fatalf("expected '9090', got %v", got.Value)
		}
	})

	// SEC-D01 — path traversal with ..
	t.Run("SEC-D01-path-traversal-dotdot", func(t *testing.T) {
		resp := d036Post(t, srv, "/tools/data-yaml-get", map[string]string{
			"file_path": "../../etc/passwd", "key": "any",
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", resp.StatusCode)
		}
	})

	// SEC-D02 — absolute path
	t.Run("SEC-D02-absolute-path", func(t *testing.T) {
		resp := d036Post(t, srv, "/tools/data-yaml-get", map[string]string{
			"file_path": "/etc/passwd", "key": "any",
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", resp.StatusCode)
		}
	})

	// SEC-D03 — YAML anchor bomb
	t.Run("SEC-D03-yaml-anchor-bomb", func(t *testing.T) {
		bomb := "a: &a x\n"
		for i := 0; i < 12; i++ {
			bomb += fmt.Sprintf("b%d: *a\n", i)
		}
		fp := "bomb.yaml"
		if err := os.WriteFile(filepath.Join(base, fp), []byte(bomb), 0o600); err != nil {
			t.Fatal(err)
		}
		resp := d036Post(t, srv, "/tools/data-yaml-get", map[string]string{
			"file_path": fp, "key": "a",
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", resp.StatusCode)
		}
	})

	// SEC-D04 — api_key masked on GET
	t.Run("SEC-D04-api-key-masked-get", func(t *testing.T) {
		fp := "secrets.yaml"
		if err := os.WriteFile(filepath.Join(base, fp), []byte("api_key: supersecret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Value  *string `json:"value"`
			Masked bool    `json:"masked"`
		}
		resp := d036Post(t, srv, "/tools/data-yaml-get", map[string]string{
			"file_path": fp, "key": "api_key",
		})
		d036Decode(t, resp, &got)
		if !got.Masked {
			t.Fatal("expected api_key to be masked")
		}
		if got.Value != nil && *got.Value == "supersecret" {
			t.Fatal("secret value must not appear in response")
		}
	})

	// SEC-D05 — jwt_token masked on SET
	t.Run("SEC-D05-jwt-masked-set", func(t *testing.T) {
		fp := "jwt.yaml"
		if err := os.WriteFile(filepath.Join(base, fp), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Value  string `json:"value"`
			Masked bool   `json:"masked"`
		}
		resp := d036Post(t, srv, "/tools/data-yaml-set", map[string]string{
			"file_path": fp, "key": "jwt_token", "value": "eyJrawToken",
		})
		d036Decode(t, resp, &got)
		if !got.Masked {
			t.Fatal("expected jwt_token to be masked")
		}
		if got.Value == "eyJrawToken" {
			t.Fatal("secret value must not appear in response")
		}
	})

	// SEC-D06 — password masked on SET (JSON)
	t.Run("SEC-D06-password-masked-json-set", func(t *testing.T) {
		fp := "db.json"
		if err := os.WriteFile(filepath.Join(base, fp), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Masked bool `json:"masked"`
		}
		resp := d036Post(t, srv, "/tools/data-json-set", map[string]string{
			"file_path": fp, "key": "password", "value": "hunter2",
		})
		d036Decode(t, resp, &got)
		if !got.Masked {
			t.Fatal("expected password to be masked")
		}
	})

	// SEC-D07 — private_key masked on GET (JSON)
	t.Run("SEC-D07-private-key-masked-json-get", func(t *testing.T) {
		fp := "pkey.json"
		if err := os.WriteFile(filepath.Join(base, fp), []byte(`{"private_key":"-----BEGIN RSA PRIVATE KEY-----"}`), 0o600); err != nil { // hygiene:synthetic-test-fixture
			t.Fatal(err)
		}
		var got struct {
			Value  *string `json:"value"`
			Masked bool    `json:"masked"`
		}
		resp := d036Post(t, srv, "/tools/data-json-get", map[string]string{
			"file_path": fp, "key": "private_key",
		})
		d036Decode(t, resp, &got)
		if !got.Masked {
			t.Fatal("expected private_key to be masked")
		}
	})

	// SEC-D08 — missing key param → 400
	t.Run("SEC-D08-missing-key-param", func(t *testing.T) {
		resp := d036Post(t, srv, "/tools/data-yaml-get", map[string]string{
			"file_path": "any.yaml",
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", resp.StatusCode)
		}
	})
}
