package deployhttp

// cd1238_gate_scope_test.go — the add-env-var governance gate must resolve the
// request workspace (X-Ukar-Workspace), not the boot workspace, so a config written
// by iac_config-manage in a federated workspace is found.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeIaCChecker struct{ ws string }

func (f fakeIaCChecker) HasEntry(context.Context, string, string) (bool, error) { return true, nil }

func TestIaCConfig_ResolvesRequestWorkspace(t *testing.T) {
	var gotWS string
	h := &DeployHandlers{d: DeployDeps{
		BootWorkspaceID: "UKAR",
		IaCConfigFactory: func(ws string) IaCConfigChecker {
			gotWS = ws
			return fakeIaCChecker{ws: ws}
		},
	}}
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.manifest-add-env-var", nil)
	req.Header.Set("X-Ukar-Workspace", "acme-api")

	if c := h.iacConfig(req); c == nil {
		t.Fatal("iacConfig returned nil with a factory set")
	}
	if gotWS != "acme-api" {
		t.Fatalf("gate must resolve the request workspace, got %q want acme-api", gotWS)
	}
}

func TestIaCConfig_FallsBackToBootWorkspaceHeaderless(t *testing.T) {
	var gotWS string
	h := &DeployHandlers{d: DeployDeps{
		BootWorkspaceID:  "UKAR",
		IaCConfigFactory: func(ws string) IaCConfigChecker { gotWS = ws; return fakeIaCChecker{} },
	}}
	req := httptest.NewRequest(http.MethodPost, "/x", nil) // no X-Ukar-Workspace
	_ = h.iacConfig(req)
	if gotWS != "UKAR" {
		t.Fatalf("headerless request must fall back to boot workspace, got %q", gotWS)
	}
}

// Legacy boot-bound IaCConfig still works when no factory is wired (unit tests).
func TestIaCConfig_LegacyFallback(t *testing.T) {
	h := &DeployHandlers{d: DeployDeps{IaCConfig: fakeIaCChecker{ws: "boot"}}}
	if c := h.iacConfig(httptest.NewRequest(http.MethodPost, "/x", nil)); c == nil {
		t.Fatal("legacy IaCConfig must be returned when no factory is set")
	}
}
