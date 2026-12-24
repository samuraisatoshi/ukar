package depapp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ShellGenerator produces GCP Cloud Run deployment shell scripts from the
// deploy entity graph. Scripts target Cloud Run services only.
type ShellGenerator struct {
	graph *GraphBuilder
}

// NewShellGenerator returns a ShellGenerator backed by the given GraphBuilder.
func NewShellGenerator(graph *GraphBuilder) *ShellGenerator {
	return &ShellGenerator{graph: graph}
}

// ShellGenInput carries the parameters for a shell generation run.
type ShellGenInput struct {
	WorkspaceDir     string
	OutputDir        string
	ProjectID        string
	Region           string
	ArtifactRegistry string
	DryRun           bool
}

// ShellGenOutput holds the rendered script contents.
type ShellGenOutput struct {
	DeployScript    string
	PreflightScript string
	RollbackScript  string
}

var deployTmpl = template.Must(template.New("deploy").Parse(`#!/usr/bin/env bash
set -euo pipefail

PROJECT="{{ .ProjectID }}"
REGION="{{ .Region }}"
REGISTRY="{{ .ArtifactRegistry }}"
{{ range .Services }}
gcloud run deploy {{ .Name }} \
  --image="${REGISTRY}/{{ .Name }}" \
  --region="${REGION}" \
  --project="${PROJECT}"
{{ end }}`))

var preflightTmpl = template.Must(template.New("preflight").Parse(`#!/usr/bin/env bash
set -euo pipefail

PROJECT="{{ .ProjectID }}"

if ! command -v gcloud &>/dev/null; then
  echo "ERROR: gcloud CLI is not installed" >&2
  exit 1
fi

gcloud auth print-access-token &>/dev/null || {
  echo "ERROR: not authenticated — run: gcloud auth login" >&2
  exit 1
}

gcloud projects describe "${PROJECT}" &>/dev/null || {
  echo "ERROR: project ${PROJECT} not found or not accessible" >&2
  exit 1
}

echo "Preflight OK"
`))

var rollbackTmpl = template.Must(template.New("rollback").Parse(`#!/usr/bin/env bash
set -euo pipefail

PROJECT="{{ .ProjectID }}"
REGION="{{ .Region }}"
{{ range .Services }}
gcloud run services update-traffic {{ .Name }} \
  --to-revisions=PREVIOUS=100 \
  --region="${REGION}" \
  --project="${PROJECT}"
{{ end }}`))

type scriptData struct {
	ProjectID        string
	Region           string
	ArtifactRegistry string
	Services         []serviceEntry
}

type serviceEntry struct {
	Name string
}

// Generate builds the three GCP Cloud Run scripts from the workspace graph.
// When DryRun is true the scripts are returned in ShellGenOutput only; when
// false they are also written to OutputDir with mode 0755.
func (g *ShellGenerator) Generate(input ShellGenInput) (*ShellGenOutput, error) {
	graph, err := g.graph.Build(input.WorkspaceDir)
	if err != nil {
		return nil, fmt.Errorf("shell-generate: graph build failed: %w", err)
	}

	data := buildScriptData(graph, input)

	deployScript, err := renderTemplate(deployTmpl, data)
	if err != nil {
		return nil, fmt.Errorf("shell-generate: deploy template: %w", err)
	}
	preflightScript, err := renderTemplate(preflightTmpl, data)
	if err != nil {
		return nil, fmt.Errorf("shell-generate: preflight template: %w", err)
	}
	rollbackScript, err := renderTemplate(rollbackTmpl, data)
	if err != nil {
		return nil, fmt.Errorf("shell-generate: rollback template: %w", err)
	}

	out := &ShellGenOutput{
		DeployScript:    deployScript,
		PreflightScript: preflightScript,
		RollbackScript:  rollbackScript,
	}

	if !input.DryRun {
		if err := writeScripts(input.OutputDir, out); err != nil {
			return nil, err
		}
	}

	return out, nil
}

func buildScriptData(graph *deploy.DeployEntityGraph, input ShellGenInput) scriptData {
	services := make([]serviceEntry, 0)
	for _, id := range graph.IDs() {
		e, _ := graph.GetEntity(id)
		if e.Kind == deploy.KindService {
			name := strings.TrimPrefix(id, "service:")
			services = append(services, serviceEntry{Name: name})
		}
	}
	return scriptData{
		ProjectID:        input.ProjectID,
		Region:           input.Region,
		ArtifactRegistry: input.ArtifactRegistry,
		Services:         services,
	}
}

func renderTemplate(tmpl *template.Template, data scriptData) (string, error) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func writeScripts(outputDir string, out *ShellGenOutput) error {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return fmt.Errorf("shell-generate: create output dir: %w", err)
	}
	scripts := map[string]string{
		"deploy.sh":    out.DeployScript,
		"preflight.sh": out.PreflightScript,
		"rollback.sh":  out.RollbackScript,
	}
	for name, content := range scripts {
		path := filepath.Join(outputDir, name)
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			return fmt.Errorf("shell-generate: write %s: %w", name, err)
		}
	}
	return nil
}
