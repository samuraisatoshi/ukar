package deployhttp

// manifest_scope_test.go — EP-117 W0: deploy manifests resolve per request to the
// governance workspace (component→orchestrator), and fall back to the boot-scoped
// Manifest service when no factory is wired (backward compat for existing tests).

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

type scopeSpyScoper struct{ mapping map[string]string }

func (s scopeSpyScoper) GovernanceScope(_ context.Context, wsID string) string {
	if v, ok := s.mapping[wsID]; ok {
		return v
	}
	return wsID
}

func TestManifest_PerRequestScope_ResolvesGovernance(t *testing.T) {
	var gotScope string
	h := NewDeployHandlers(DeployDeps{
		ManifestFactory: func(scope string) DeployManifestSvc {
			gotScope = scope
			return &saveSpyManifestSvc{}
		},
		Workspaces:      scopeSpyScoper{mapping: map[string]string{"COMP": "ORCH"}},
		BootWorkspaceID: "BOOT",
	})

	// Component request → scope resolves to its orchestrator.
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-save", strings.NewReader(`{"manifest":{"service":"api","env":"dev"}}`))
	r.Header.Set("X-Ukar-Workspace", "COMP")
	h.handleManifestSave(httptest.NewRecorder(), r)
	if gotScope != "ORCH" {
		t.Fatalf("component request must scope to orchestrator; got %q", gotScope)
	}

	// No header → boot workspace.
	r2 := httptest.NewRequest("POST", "/tools/deploy.manifest-save", strings.NewReader(`{"manifest":{"service":"api","env":"dev"}}`))
	h.handleManifestSave(httptest.NewRecorder(), r2)
	if gotScope != "BOOT" {
		t.Fatalf("no header must scope to boot workspace; got %q", gotScope)
	}

	// Standalone (no mapping) → self.
	r3 := httptest.NewRequest("POST", "/tools/deploy.manifest-save", strings.NewReader(`{"manifest":{"service":"api","env":"dev"}}`))
	r3.Header.Set("X-Ukar-Workspace", "SOLO")
	h.handleManifestSave(httptest.NewRecorder(), r3)
	if gotScope != "SOLO" {
		t.Fatalf("standalone request must scope to itself; got %q", gotScope)
	}
}

func TestManifest_FallbackWhenNoFactory(t *testing.T) {
	spy := &saveSpyManifestSvc{}
	h := NewDeployHandlers(DeployDeps{Manifest: spy}) // no factory → fallback path
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-save", strings.NewReader(`{"manifest":{"service":"api","env":"dev"}}`))
	h.handleManifestSave(httptest.NewRecorder(), r)
	if spy.saved == nil {
		t.Fatal("boot-scoped Manifest must be used when ManifestFactory is nil")
	}
}
