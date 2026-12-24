package envsethttp_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	envsethttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/envset"
)

// newEnvsetTestServer builds an httptest.Server backed by a real EnvSetHandlers
// whose boot workspace is bootWS. The underlying *envset.Service is nil — this
// is intentional: the workspace-mismatch guard fires *before* the service is
// called, so nil is safe for all mismatch test cases.
func newEnvsetTestServer(bootWS string) *httptest.Server {
	h := envsethttp.NewEnvSetHandlers(nil).WithBootWorkspaceID(bootWS)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// postJSONWithHeader makes a POST with a JSON body and an optional
// X-Ukar-Workspace header. It returns the response and closes it automatically.
func postJSONWithHeader(t *testing.T, srv *httptest.Server, path string, body any, wsHeader string) *http.Response {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(b))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if wsHeader != "" {
		req.Header.Set("X-Ukar-Workspace", wsHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

// TestEnvsetCreate_WorkspaceMismatch_403 verifies that envset-create returns
// 403 when workspace_id in the body differs from the session's effective
// workspace (X-Ukar-Workspace header). Fix 1 — CD-703.
func TestEnvsetCreate_WorkspaceMismatch_403(t *testing.T) {
	srv := newEnvsetTestServer("ws-boot")
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/envset-create",
		map[string]string{"workspace_id": "ws-evil", "name": "test"},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("mismatch: want 403, got %d", resp.StatusCode)
	}
}

// TestEnvsetCreate_WorkspaceMatch_NotForbidden verifies that matching
// workspace_id (via boot fallback) does NOT return 403. The nil service will
// panic after the guard passes (causing an EOF/connection-reset), which proves
// the guard did NOT reject the request — the test tolerates any non-403 outcome.
func TestEnvsetCreate_WorkspaceMatch_NotForbidden(t *testing.T) {
	srv := newEnvsetTestServer("ws-boot")
	defer srv.Close()

	b, _ := json.Marshal(map[string]string{"workspace_id": "ws-boot", "name": "test"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/tools/envset-create", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", "ws-boot")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// EOF/connection-reset from nil-service panic is expected and proves the
		// guard was NOT the failure point (i.e. no 403 was returned).
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("matching workspace must NOT return 403; got %d", resp.StatusCode)
	}
}

// TestEnvsetSnapshot_WorkspaceMismatch_403 — same guard on snapshot.
func TestEnvsetSnapshot_WorkspaceMismatch_403(t *testing.T) {
	srv := newEnvsetTestServer("ws-boot")
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/envset-snapshot",
		map[string]interface{}{"workspace_id": "ws-evil", "config_id": "c1", "vars": map[string]string{}},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("snapshot mismatch: want 403, got %d", resp.StatusCode)
	}
}

// TestEnvsetDelete_WorkspaceMismatch_403 — same guard on delete.
func TestEnvsetDelete_WorkspaceMismatch_403(t *testing.T) {
	srv := newEnvsetTestServer("ws-boot")
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/envset-delete",
		map[string]interface{}{"workspace_id": "ws-evil", "config_id": "c1", "confirm": true},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("delete mismatch: want 403, got %d", resp.StatusCode)
	}
}

// TestEnvsetMerge_WorkspaceMismatch_403 — same guard on merge.
func TestEnvsetMerge_WorkspaceMismatch_403(t *testing.T) {
	srv := newEnvsetTestServer("ws-boot")
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/envset-merge",
		map[string]interface{}{"workspace_id": "ws-evil", "target_config_id": "t1", "source_hash": "h", "strategy": "ours"},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("merge mismatch: want 403, got %d", resp.StatusCode)
	}
}

// TestEnvsetBaseline_WorkspaceMismatch_403 — same guard on baseline.
func TestEnvsetBaseline_WorkspaceMismatch_403(t *testing.T) {
	srv := newEnvsetTestServer("ws-boot")
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/envset-baseline",
		map[string]interface{}{"workspace_id": "ws-evil", "config_id": "c1", "reason": "test"},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("baseline mismatch: want 403, got %d", resp.StatusCode)
	}
}

// TestEnvsetCreate_NoBootWS_NoBlock verifies that when the server has no
// boot workspace configured (legacy/test deploy), the guard is skipped and
// the request is not incorrectly blocked. Nil service may cause a panic/EOF
// after the guard layer — that is expected and proves the guard did NOT fire.
func TestEnvsetCreate_NoBootWS_NoBlock(t *testing.T) {
	srv := newEnvsetTestServer("") // no boot workspace
	defer srv.Close()

	b, _ := json.Marshal(map[string]string{"workspace_id": "anything", "name": "test"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/tools/envset-create", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// EOF from nil-service panic — proves guard did not block the request.
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("no boot ws: must not block with 403; got %d", resp.StatusCode)
	}
}
