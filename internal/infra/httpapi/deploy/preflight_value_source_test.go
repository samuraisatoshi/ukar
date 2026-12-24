package deployhttp

// preflight_value_source_test.go — EP-115 W5: the config-value-source preflight
// check blocks a deploy when an infra-derived manifest key cannot be resolved
// from the ICG graph, and passes when it resolves.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// fakeManifestSvc embeds DeployManifestSvc so only the methods preflight calls
// need real implementations; any other call panics (nil interface), which keeps
// the fake honest about what preflight actually uses.
type fakeManifestSvc struct {
	DeployManifestSvc
	manifest deploy.Manifest
}

func (f fakeManifestSvc) Get(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	return f.manifest, nil
}
func (f fakeManifestSvc) List(_ context.Context, _ deploy.Env) ([]deploy.Manifest, error) {
	return []deploy.Manifest{f.manifest}, nil
}
func (f fakeManifestSvc) Validate(_ context.Context, _ string, _ deploy.Env) ([]string, error) {
	return nil, nil
}

type fakeConfigResolver struct {
	resolved map[string]string
}

func (f fakeConfigResolver) ResolveConfig(_ context.Context, _ string) (map[string]string, []string, error) {
	return f.resolved, nil, nil
}
func (f fakeConfigResolver) CatalogKeys() []string { return []string{"VPC_CONNECTOR"} }

func runPreflight(t *testing.T, deps DeployDeps) preflightResp {
	t.Helper()
	h := NewDeployHandlers(deps)
	body := `{"workspace_id":"ws","service":"api","env":"qa"}`
	r := httptest.NewRequest("POST", "/tools/deploy.preflight", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handlePreflight(w, r)
	var resp preflightResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp
}

func findCheck(checks []preflightCheck, name string) (preflightCheck, bool) {
	for _, c := range checks {
		if c.Name == name {
			return c, true
		}
	}
	return preflightCheck{}, false
}

func TestPreflight_ValueSource_BlocksUnresolvableKey(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"),
		EnvVars: []deploy.EnvVar{{Key: "VPC_CONNECTOR", Value: "hand-typed"}}}
	resp := runPreflight(t, DeployDeps{
		Manifest: fakeManifestSvc{manifest: m},
		Config:   fakeConfigResolver{resolved: map[string]string{}}, // VPC_CONNECTOR not derivable
	})
	if resp.OK {
		t.Fatal("preflight must fail when an infra-derived key is not resolvable from the graph")
	}
	c, ok := findCheck(resp.Checks, "config-value-source")
	if !ok || c.Status != "fail" {
		t.Fatalf("config-value-source check = %+v, want fail", c)
	}
	if !strings.Contains(c.Detail, "VPC_CONNECTOR") {
		t.Errorf("detail should name the offending key: %q", c.Detail)
	}
}

func TestPreflight_ValueSource_PassesWhenResolvable(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"),
		EnvVars: []deploy.EnvVar{{Key: "VPC_CONNECTOR", Value: "acme-api-connector"}}}
	resp := runPreflight(t, DeployDeps{
		Manifest: fakeManifestSvc{manifest: m},
		Config:   fakeConfigResolver{resolved: map[string]string{"VPC_CONNECTOR": "acme-api-connector"}},
	})
	c, ok := findCheck(resp.Checks, "config-value-source")
	if !ok || c.Status != "ok" {
		t.Fatalf("config-value-source check = %+v, want ok", c)
	}
	if !resp.OK {
		t.Errorf("preflight should pass when every infra-derived key resolves; checks=%+v", resp.Checks)
	}
}

func TestPreflight_ValueSource_SkipsWhenResolverNil(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa")}
	resp := runPreflight(t, DeployDeps{Manifest: fakeManifestSvc{manifest: m}}) // Config nil
	c, ok := findCheck(resp.Checks, "config-value-source")
	if !ok || c.Status != "skip" {
		t.Fatalf("config-value-source check = %+v, want skip when resolver nil", c)
	}
}
