package deployhttp

// preflight_required_env_test.go — CD-CONTRACT-REQUIRED-ENV: env exigida por
// contrato ausente do manifest bloqueia o preflight, nominal; presente passa;
// resolver nil = skip explícito.

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type fakeRequiredEnvSvc struct {
	required map[string][]string
	err      error
}

func (f fakeRequiredEnvSvc) RequiredEnvFor(_ context.Context, _ []string, _ string) (map[string][]string, error) {
	return f.required, f.err
}

func TestPreflight_ContractRequiredEnv_MissingKeyBlocks(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"),
		EnvVars: []deploy.EnvVar{{Key: "PRESENT", Value: "x"}}}
	deps := DeployDeps{
		Manifest:    fakeManifestSvc{manifest: m},
		RequiredEnv: fakeRequiredEnvSvc{required: map[string][]string{"contracts/api/uploads.md": {"PRESENT", "SENDGRID_API_KEY"}}},
	}
	resp := runPreflight(t, deps)
	if resp.OK {
		t.Fatal("key exigida por contrato ausente do manifest deve bloquear")
	}
	c, ok := findCheck(resp.Checks, "contract-required-env")
	if !ok || c.Status != "fail" {
		t.Fatalf("contract-required-env = %+v, want fail", c)
	}
	if !strings.Contains(c.Detail, "contracts/api/uploads.md") || !strings.Contains(c.Detail, "SENDGRID_API_KEY") {
		t.Errorf("detail deve nomear contrato e keys faltantes: %q", c.Detail)
	}
	if strings.Contains(c.Detail, "PRESENT") {
		t.Errorf("key presente não deve aparecer como faltante: %q", c.Detail)
	}
}

func TestPreflight_ContractRequiredEnv_AllPresentPasses(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"),
		EnvVars: []deploy.EnvVar{{Key: "SENDGRID_API_KEY", Value: "sendgrid-key:latest", Secret: true}}}
	deps := DeployDeps{
		Manifest:    fakeManifestSvc{manifest: m},
		RequiredEnv: fakeRequiredEnvSvc{required: map[string][]string{"c1": {"SENDGRID_API_KEY"}}},
	}
	resp := runPreflight(t, deps)
	c, _ := findCheck(resp.Checks, "contract-required-env")
	if c.Status != "ok" {
		t.Fatalf("contract-required-env = %+v, want ok", c)
	}
	if !resp.OK {
		t.Errorf("preflight deve passar com todas as keys exigidas presentes; checks=%+v", resp.Checks)
	}
}

func TestPreflight_ContractRequiredEnv_NilSvcSkips(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa")}
	resp := runPreflight(t, DeployDeps{Manifest: fakeManifestSvc{manifest: m}})
	c, ok := findCheck(resp.Checks, "contract-required-env")
	if !ok || c.Status != "skip" {
		t.Fatalf("contract-required-env = %+v, want skip com resolver nil", c)
	}
}
