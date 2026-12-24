package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// fakeGuard is a test double for gitGuard (the internal interface in azurepr.go).
// Exported via a package-level constructor so tests in the _test package can use it.
// We implement wsapp.GuardResult-returning Evaluate — same signature as *wsapp.GitGuard.
type fakeGuard struct {
	result wsapp.GuardResult
	err    error
}

func (f *fakeGuard) Evaluate(_ context.Context, _ wsapp.GuardInput) (wsapp.GuardResult, error) {
	return f.result, f.err
}

// newDeniedGuard returns a fakeGuard that always denies.
func newDeniedGuard(message string) *fakeGuard {
	return &fakeGuard{
		result: wsapp.GuardResult{
			Decision: wsapp.Decision{
				Allowed:   false,
				Invariant: "I4",
				Message:   message,
			},
		},
	}
}

// newAzurePRTestServer builds an httptest.Server with a real AzurePRHandlers
// using a fake guard. The PRService is nil — tests only exercise the guard layer.
func newAzurePRTestServerWithGuard(g httpapi.GitGuardEvaluator) *httptest.Server {
	h := httpapi.NewAzurePRHandlersWithGuard(nil, g)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func azurePRPost(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

// TestAzurePRUpdate_GuardDenied_Forbidden verifies that handleUpdate rejects
// when the guard decision is Allowed=false. Fix 2 — CD-703.
func TestAzurePRUpdate_GuardDenied_Forbidden(t *testing.T) {
	srv := newAzurePRTestServerWithGuard(newDeniedGuard("denied by test"))
	defer srv.Close()

	resp := azurePRPost(t, srv, "/tools/azure-pr-update",
		map[string]interface{}{"workspace_id": "ws1", "pr_id": 1})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("guard denied: want 403, got %d", resp.StatusCode)
	}
}

// TestAzurePRMerge_GuardDenied_Forbidden — same guard check on merge.
func TestAzurePRMerge_GuardDenied_Forbidden(t *testing.T) {
	srv := newAzurePRTestServerWithGuard(newDeniedGuard("merge denied"))
	defer srv.Close()

	resp := azurePRPost(t, srv, "/tools/azure-pr-merge",
		map[string]interface{}{"workspace_id": "ws1", "pr_id": 1})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("guard denied on merge: want 403, got %d", resp.StatusCode)
	}
}

// TestAzurePRAbandon_GuardDenied_Forbidden — same guard check on abandon.
func TestAzurePRAbandon_GuardDenied_Forbidden(t *testing.T) {
	srv := newAzurePRTestServerWithGuard(newDeniedGuard("abandon denied"))
	defer srv.Close()

	resp := azurePRPost(t, srv, "/tools/azure-pr-abandon",
		map[string]interface{}{"workspace_id": "ws1", "pr_id": 1})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("guard denied on abandon: want 403, got %d", resp.StatusCode)
	}
}

// TestAzurePRUpdate_NilGuard_Proceeds verifies that update proceeds (not 403)
// when guard is nil (backward-compat mode). May return 500 from nil PRService.
func TestAzurePRUpdate_NilGuard_Proceeds(t *testing.T) {
	srv := newAzurePRTestServerWithGuard(nil)
	defer srv.Close()

	resp := azurePRPost(t, srv, "/tools/azure-pr-update",
		map[string]interface{}{"pr_id": 1})
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("nil guard: must not return 403; got %d", resp.StatusCode)
	}
}
