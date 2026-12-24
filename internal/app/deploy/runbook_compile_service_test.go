package depapp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

type stubManifests struct{ m map[string]deploy.Manifest }

func key(s string, e deploy.Env) string { return s + "|" + string(e) }

func (s stubManifests) GetManifest(_ context.Context, svc string, env deploy.Env) (deploy.Manifest, error) {
	if m, ok := s.m[key(svc, env)]; ok {
		return m, nil
	}
	return deploy.Manifest{}, deploy.ErrNotFound
}
func (s stubManifests) SaveManifest(context.Context, deploy.Manifest) error { return nil }
func (s stubManifests) ListManifests(context.Context, deploy.Env) ([]deploy.Manifest, error) {
	return nil, nil
}
func (s stubManifests) DeleteManifest(context.Context, string, deploy.Env) error { return nil }

// fullManifest exercises every renderable field — the completeness fixture.
func fullManifest() deploy.Manifest {
	return deploy.Manifest{
		WorkloadType: deploy.WorkloadCloudRun,
		Service:      "core-api",
		Env:          deploy.Env("dev"),
		Image:        "us-central1-docker.pkg.dev/p/repo/core-api:1.2.3",
		EnvVars: []deploy.EnvVar{
			{Key: "NODE_ENV", Value: "production"},
			{Key: "CORS_ORIGIN", Value: "https://a.example,https://b.example"}, // comma — must survive
			{Key: "JWT_SECRET", Value: "jwt-secret:latest", Secret: true},
		},
		IAM:             []deploy.IAMBinding{{Member: "serviceAccount:invoker@p.iam.gserviceaccount.com", Role: "roles/run.invoker"}},
		ServiceAccounts: []string{"acme-api-service@p.iam.gserviceaccount.com"},
		Subscriptions:   []string{"menu-uploads-core-api"},
		Network:         deploy.NetworkSpec{VPC: "acme-api-connector", IngressInternal: true},
		Workload:        deploy.WorkloadSpec{CPU: "2", Memory: "2Gi", MinInstances: 1, MaxInstances: 10},
		Ownership:       shared.Ownership{OwnerWorkspaceID: "BACK-END"},
	}
}

func newSvc(m deploy.Manifest) *RunbookCompileService {
	repo := stubManifests{m: map[string]deploy.Manifest{key(m.Service, m.Env): m}}
	return NewRunbookCompileService(repo, NewGcloudStepRenderer(), nil)
}

func flatten(c deploy.CompiledRunbook) string {
	var b strings.Builder
	for _, p := range c.Phases {
		fmt.Fprintf(&b, "## %s\n", p.Name)
		for _, s := range p.Steps {
			b.WriteString(s.Command)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestCompile_Deterministic(t *testing.T) {
	svc := newSvc(fullManifest())
	p := CompileParams{Service: "core-api", Env: deploy.Env("dev"), WorkspaceID: "acme-api", RuntimePrefix: "acme-api-",
		RuntimeOverrides: map[string]string{"core-api": "acme-api-backend"}}
	a, err := svc.Compile(context.Background(), p)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	b, err := svc.Compile(context.Background(), p)
	if err != nil {
		t.Fatalf("compile 2: %v", err)
	}
	if flatten(a) != flatten(b) {
		t.Fatal("same input must produce byte-identical runbooks")
	}
	if a.RuntimeName != "acme-api-backend" {
		t.Fatalf("override must win: %s", a.RuntimeName)
	}
}

// Completeness: every non-empty manifest field must surface in the rendered
// runbook — the legacy ShellGenerator failure mode (silently dropped fields).
func TestCompile_Completeness(t *testing.T) {
	svc := newSvc(fullManifest())
	c, err := svc.Compile(context.Background(), CompileParams{Service: "core-api", Env: deploy.Env("dev"), WorkspaceID: "acme-api", RuntimePrefix: "acme-api-"})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	out := flatten(c)
	must := []string{
		"us-central1-docker.pkg.dev/p/repo/core-api:1.2.3",
		"NODE_ENV=production",
		"CORS_ORIGIN=https://a.example,https://b.example", // intact despite commas
		"--set-env-vars='^@^",                             // custom delimiter in place
		"JWT_SECRET=jwt-secret:latest",
		"--set-secrets=",
		"--service-account='acme-api-service@p.iam.gserviceaccount.com'",
		"--vpc-connector='acme-api-connector'",
		"--ingress=internal",
		"--no-allow-unauthenticated",
		"--cpu='2'", "--memory='2Gi'", "--min-instances=1", "--max-instances=10",
		"roles/run.invoker", "serviceAccount:invoker@p.iam.gserviceaccount.com",
		"menu-uploads-core-api",
		"gcloud secrets describe", "jwt-secret",
		"deploy.preflight",
		"gcloud services enable", "pubsub.googleapis.com", "secretmanager.googleapis.com",
		"gcloud run deploy acme-api-core-api",
		"{{project}}", "{{region}}",
	}
	for _, s := range must {
		if !strings.Contains(out, s) {
			t.Errorf("campo do manifest ausente no runbook: %q", s)
		}
	}
	// Secret VALUES must never appear — only references (name:version).
	if strings.Contains(out, "--set-env-vars='^@^JWT_SECRET") {
		t.Error("secret must not be rendered as a literal env var")
	}
}

func TestCompile_FatalErrors(t *testing.T) {
	base := fullManifest()

	t.Run("manifest missing", func(t *testing.T) {
		svc := newSvc(base)
		if _, err := svc.Compile(context.Background(), CompileParams{Service: "ghost", Env: deploy.Env("dev"), WorkspaceID: "W"}); err == nil {
			t.Fatal("missing manifest must be fatal")
		}
	})
	t.Run("empty image", func(t *testing.T) {
		m := base
		m.Image = ""
		svc := newSvc(m)
		if _, err := svc.Compile(context.Background(), CompileParams{Service: m.Service, Env: m.Env, WorkspaceID: "W"}); err == nil {
			t.Fatal("empty image must be fatal for cloud-run")
		}
	})
	t.Run("unsupported workload", func(t *testing.T) {
		m := base
		m.WorkloadType = deploy.WorkloadStaticSite
		svc := newSvc(m)
		if _, err := svc.Compile(context.Background(), CompileParams{Service: m.Service, Env: m.Env, WorkspaceID: "W"}); err == nil {
			t.Fatal("static-site must be an explicit unsupported error, not a fallback")
		}
	})
	t.Run("project unresolved", func(t *testing.T) {
		repo := stubManifests{m: map[string]deploy.Manifest{key(base.Service, base.Env): base}}
		svc := NewRunbookCompileService(repo, NewGcloudStepRenderer(), failingProjects{})
		if _, err := svc.Compile(context.Background(), CompileParams{Service: base.Service, Env: base.Env, WorkspaceID: "W"}); err == nil {
			t.Fatal("unresolved project must be fatal when a resolver is wired")
		}
	})
}

type failingProjects struct{}

func (failingProjects) ProjectFor(context.Context, deploy.Env) (string, error) {
	return "", fmt.Errorf("no project registered")
}
