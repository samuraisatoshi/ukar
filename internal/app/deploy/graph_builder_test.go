package depapp

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func writeWorkspace(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}
	return dir
}

const validDeploy = `
services:
  - name: api
    attributes:
      image: gcr.io/proj/api:latest
      region: us-central1
    requires: [image]
    dependsOn:
      - kind: service-account
        id: service-account:api-sa
serviceAccounts:
  - name: api-sa
    attributes:
      project: proj
`

func TestBuildParsesDeployFile(t *testing.T) {
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": validDeploy})

	g, err := NewGraphBuilder().Build(dir)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}
	if g.Len() != 2 {
		t.Fatalf("graph size = %d, want 2", g.Len())
	}

	api, ok := g.GetEntity("service:api")
	if !ok {
		t.Fatal("service:api not found")
	}
	if api.Kind != deploy.KindService || api.Source != deploy.SourceDeploy {
		t.Errorf("unexpected kind/source: %v/%v", api.Kind, api.Source)
	}
	if api.Attributes["region"] != "us-central1" {
		t.Errorf("region attribute = %v, want us-central1", api.Attributes["region"])
	}

	deps := g.GetDependencies("service:api")
	if len(deps) != 1 || deps[0].ID != "service-account:api-sa" {
		t.Errorf("unexpected dependencies: %v", deps)
	}

	order, err := g.TopologicalSort()
	if err != nil {
		t.Fatalf("TopologicalSort: %v", err)
	}
	if order[0] != "service-account:api-sa" {
		t.Errorf("service account must deploy before service, got %v", order)
	}
}

func TestBuildMissingDeployFileFails(t *testing.T) {
	dir := writeWorkspace(t, map[string]string{})
	if _, err := NewGraphBuilder().Build(dir); !errors.Is(err, ErrDeployFileNotFound) {
		t.Fatalf("expected ErrDeployFileNotFound, got %v", err)
	}
}

func TestBuildCyclicDependencyFails(t *testing.T) {
	cyclic := `
services:
  - name: a
    dependsOn:
      - kind: service
        id: service:b
  - name: b
    dependsOn:
      - kind: service
        id: service:a
`
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": cyclic})
	_, err := NewGraphBuilder().Build(dir)
	if !errors.Is(err, deploy.ErrCyclicDependency) {
		t.Fatalf("expected ErrCyclicDependency, got %v", err)
	}
}

func TestBuildMissingRequiredAttrFails(t *testing.T) {
	missing := `
services:
  - name: api
    requires: [image]
`
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": missing})
	_, err := NewGraphBuilder().Build(dir)
	if !errors.Is(err, ErrGraphValidation) {
		t.Fatalf("expected ErrGraphValidation, got %v", err)
	}
}

func TestBuildUnresolvedRequiredRefFails(t *testing.T) {
	unresolved := `
services:
  - name: api
    dependsOn:
      - kind: secret
        id: secret:absent
`
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": unresolved})
	_, err := NewGraphBuilder().Build(dir)
	if !errors.Is(err, ErrGraphValidation) {
		t.Fatalf("expected ErrGraphValidation, got %v", err)
	}
}

func TestBuildOptionalRefDoesNotFail(t *testing.T) {
	optional := `
services:
  - name: api
    dependsOn:
      - kind: secret
        id: secret:absent
        optional: true
`
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": optional})
	if _, err := NewGraphBuilder().Build(dir); err != nil {
		t.Fatalf("optional missing dependency should not fail: %v", err)
	}
}

func TestBuildMergesEventWorkflow(t *testing.T) {
	deployYAML := `
subscriptions:
  - name: api-sub
    dependsOn:
      - kind: topic
        id: topic:orders
`
	eventYAML := `
topics:
  - name: orders
`
	dir := writeWorkspace(t, map[string]string{
		"deploy.ukar.yaml":         deployYAML,
		"event-workflow.ukar.yaml": eventYAML,
	})

	g, err := NewGraphBuilder().Build(dir)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}
	topic, ok := g.GetEntity("topic:orders")
	if !ok {
		t.Fatal("topic:orders from event-workflow not merged")
	}
	if topic.Source != deploy.SourceEventWorkflow {
		t.Errorf("topic source = %v, want event-workflow", topic.Source)
	}
}

func TestBuildAbsentEventWorkflowIsNotError(t *testing.T) {
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": validDeploy})
	if _, err := NewGraphBuilder().Build(dir); err != nil {
		t.Fatalf("absent event-workflow file must not error: %v", err)
	}
}

func TestBuildMalformedYAMLFails(t *testing.T) {
	dir := writeWorkspace(t, map[string]string{"deploy.ukar.yaml": "services: [::::invalid"})
	_, err := NewGraphBuilder().Build(dir)
	if !errors.Is(err, ErrYAMLParse) {
		t.Fatalf("expected ErrYAMLParse, got %v", err)
	}
}
