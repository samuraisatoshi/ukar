package extractor

import (
	"strings"
	"testing"
)

func TestDetectYAMLSchema_KindAloneIsNotKubernetes(t *testing.T) {
	src := `version: '2'
kind: backend
target:
  project: my-project
  region: us-central1
environment:
  FOO:
    source: literal
    default: bar
`
	schema := detectYAMLSchema(strings.Split(src, "\n"))
	if schema != yamlSchemaGeneric {
		t.Errorf("schema = %v, want yamlSchemaGeneric (bare kind: must not trigger Kubernetes)", schema)
	}
}

func TestDetectYAMLSchema_KindPlusAPIVersionIsKubernetes(t *testing.T) {
	src := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
`
	schema := detectYAMLSchema(strings.Split(src, "\n"))
	if schema != yamlSchemaKubernetes {
		t.Errorf("schema = %v, want yamlSchemaKubernetes", schema)
	}
}

func TestExtractFile_DeployManifestShape_ProducesEntities(t *testing.T) {
	src := `version: '2'
kind: backend
target:
  project: my-project
  region: us-central1
environment:
  FOO:
    source: literal
    default: bar
`
	e := NewYAMLFileExtractor()
	result, err := e.ExtractFile("deploy.acme-api.back-end.yaml", []byte(src), "ws-1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}
	if len(result.Entities) == 0 {
		t.Fatal("want > 0 entities for a deploy-manifest-shaped YAML, got 0")
	}
}

func TestExtractFile_KubernetesManifest_NoRegression(t *testing.T) {
	src := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
`
	e := NewYAMLFileExtractor()
	result, err := e.ExtractFile("deployment.yaml", []byte(src), "ws-1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}
	if len(result.Entities) != 1 || result.Entities[0].Name != "Deployment/my-app" {
		t.Fatalf("want single entity Deployment/my-app, got %+v", result.Entities)
	}
}
