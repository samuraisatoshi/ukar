package depapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTestWorkspace(t *testing.T, serviceName string) string {
	t.Helper()
	dir := t.TempDir()
	yaml := "services:\n  - name: " + serviceName + "\n    attributes:\n      image: gcr.io/test/" + serviceName + "\n"
	if err := os.WriteFile(filepath.Join(dir, "deploy.ukar.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestShellGenerator_DryRun_HasAllScripts(t *testing.T) {
	wsDir := makeTestWorkspace(t, "my-svc")
	g := NewShellGenerator(NewGraphBuilder())
	out, err := g.Generate(ShellGenInput{
		WorkspaceDir:     wsDir,
		OutputDir:        t.TempDir(),
		ProjectID:        "proj-123",
		Region:           "us-central1",
		ArtifactRegistry: "gcr.io/proj-123",
		DryRun:           true,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if strings.TrimSpace(out.DeployScript) == "" {
		t.Error("DeployScript is empty")
	}
	if strings.TrimSpace(out.PreflightScript) == "" {
		t.Error("PreflightScript is empty")
	}
	if strings.TrimSpace(out.RollbackScript) == "" {
		t.Error("RollbackScript is empty")
	}
}

func TestShellGenerator_DryRun_ContainsServiceName(t *testing.T) {
	const svc = "payments-api"
	wsDir := makeTestWorkspace(t, svc)
	g := NewShellGenerator(NewGraphBuilder())
	out, err := g.Generate(ShellGenInput{
		WorkspaceDir:     wsDir,
		OutputDir:        t.TempDir(),
		ProjectID:        "proj-abc",
		Region:           "europe-west1",
		ArtifactRegistry: "gcr.io/proj-abc",
		DryRun:           true,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.Contains(out.DeployScript, svc) {
		t.Errorf("DeployScript does not contain service name %q", svc)
	}
	if !strings.Contains(out.RollbackScript, svc) {
		t.Errorf("RollbackScript does not contain service name %q", svc)
	}
}
