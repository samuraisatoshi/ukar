package obshttp

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/pipeline"
)

// availableStacks lists the stack names accepted by pipeline.init.
var availableStacks = []string{
	"typescript-app", "typescript-lib", "python", "swift", "kotlin", "go-binary",
}

// validStack returns true when name is a known stack.
func validStack(name string) bool {
	for _, s := range availableStacks {
		if s == name {
			return true
		}
	}
	return false
}

// PipelineSvc is the domain surface consumed by HTTP handlers.
type PipelineSvc interface {
	Activate(pipelineID, branch string) (pipeline.PipelineRun, error)
	Cancel(runID string) (pipeline.PipelineRun, error)
	Query(pipelineID string) (pipeline.PipelineRun, error)
	Retry(runID string) (pipeline.PipelineRun, error)
	Init(name, projectID string) (pipeline.Pipeline, error)
	BumpVersion(pipelineID, newVersion string) (pipeline.Pipeline, error)
}

// PipelineHandlers dispatches POST /tools/pipeline.* requests.
type PipelineHandlers struct{ svc PipelineSvc }

// NewPipelineHandlers constructs PipelineHandlers.
func NewPipelineHandlers(svc PipelineSvc) *PipelineHandlers {
	return &PipelineHandlers{svc: svc}
}

// Register attaches every pipeline endpoint to mux.
func (h *PipelineHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/pipeline.activate", h.handleActivate)
	mux.HandleFunc("POST /tools/pipeline.cancel", h.handleCancel)
	mux.HandleFunc("POST /tools/pipeline.query", h.handleQuery)
	mux.HandleFunc("POST /tools/pipeline.retry", h.handleRetry)
	mux.HandleFunc("POST /tools/pipeline.init", h.handleInit)
	mux.HandleFunc("POST /tools/pipeline.version-bump", h.handleVersionBump)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type pipelineActivateReq struct {
	PipelineID string `json:"pipeline_id"`
	Branch     string `json:"branch"`
}

// pipelineRunIDReq accepts pipeline_id (preferred) or run_id for backward compat.
type pipelineRunIDReq struct {
	PipelineID string `json:"pipeline_id,omitempty"`
	RunID      string `json:"run_id,omitempty"`
}

func (r pipelineRunIDReq) id() string {
	if strings.TrimSpace(r.PipelineID) != "" {
		return r.PipelineID
	}
	return r.RunID
}

type pipelineQueryReq struct {
	PipelineID string `json:"pipeline_id"`
}

type pipelineDefInitReq struct {
	Name      string `json:"name"`
	ProjectID string `json:"project_id"`
	Stack     string `json:"stack,omitempty"` // default: typescript-app
}

type scaffoldFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type pipelineInitResp struct {
	Pipeline      pipeline.Pipeline `json:"pipeline"`
	ScaffoldFiles []scaffoldFile    `json:"scaffold_files"`
}

type pipelineQueryResp struct {
	Pipeline  pipeline.PipelineRun `json:"pipeline"`
	Templates []string             `json:"templates"`
}

type pipelineVersionBumpReq struct {
	PipelineID   string `json:"pipeline_id"`
	NewVersion   string `json:"new_version"`
	WorkspaceDir string `json:"workspace_dir,omitempty"`
	Stack        string `json:"stack,omitempty"`
}

type pipelineVersionBumpResp struct {
	Pipeline    pipeline.Pipeline `json:"pipeline"`
	FileUpdated bool              `json:"file_updated"`
	Path        string            `json:"path,omitempty"`
}

// ── Handlers ──────────────────────────────────────────────────────────

func (h *PipelineHandlers) handleActivate(w http.ResponseWriter, r *http.Request) {
	var req pipelineActivateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.PipelineID) == "" {
		writeError(w, http.StatusBadRequest, "pipeline_id is required")
		return
	}
	result, err := h.svc.Activate(req.PipelineID, req.Branch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *PipelineHandlers) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req pipelineRunIDReq
	if !decodeJSON(w, r, &req) {
		return
	}
	id := req.id()
	if id == "" {
		writeError(w, http.StatusBadRequest, "pipeline_id or run_id is required")
		return
	}
	result, err := h.svc.Cancel(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *PipelineHandlers) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req pipelineQueryReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.PipelineID) == "" {
		writeError(w, http.StatusBadRequest, "pipeline_id is required")
		return
	}
	run, err := h.svc.Query(req.PipelineID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pipelineQueryResp{Pipeline: run, Templates: availableStacks})
}

func (h *PipelineHandlers) handleRetry(w http.ResponseWriter, r *http.Request) {
	var req pipelineRunIDReq
	if !decodeJSON(w, r, &req) {
		return
	}
	id := req.id()
	if id == "" {
		writeError(w, http.StatusBadRequest, "pipeline_id or run_id is required")
		return
	}
	result, err := h.svc.Retry(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *PipelineHandlers) handleInit(w http.ResponseWriter, r *http.Request) {
	var req pipelineDefInitReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		writeError(w, http.StatusBadRequest, "project_id is required")
		return
	}
	stack := req.Stack
	if stack == "" {
		stack = "typescript-app"
	}
	if !validStack(stack) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown stack %q — valid values: %s",
			stack, strings.Join(availableStacks, ", ")))
		return
	}
	result, err := h.svc.Init(req.Name, req.ProjectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pipelineInitResp{
		Pipeline:      result,
		ScaffoldFiles: scaffoldFilesForStack(req.Name, stack),
	})
}

// scaffoldFilesForStack returns starter files for the requested stack.
func scaffoldFilesForStack(name, stack string) []scaffoldFile {
	switch stack {
	case "typescript-lib":
		return []scaffoldFile{
			{Name: "package.json", Content: fmt.Sprintf(`{"name":%q,"version":"0.1.0","main":"dist/index.js","types":"dist/index.d.ts","scripts":{"build":"tsc","test":"jest"}}`, name)},
			{Name: "tsconfig.json", Content: `{"compilerOptions":{"target":"ES2020","module":"commonjs","declaration":true,"outDir":"dist","strict":true}}`},
			{Name: "src/index.ts", Content: fmt.Sprintf("// %s library entry point\nexport {};\n", name)},
		}
	case "python":
		return []scaffoldFile{
			{Name: "pyproject.toml", Content: fmt.Sprintf("[project]\nname = %q\nversion = \"0.1.0\"\n", name)},
			{Name: "src/__init__.py", Content: fmt.Sprintf("# %s\n", name)},
		}
	case "swift":
		return []scaffoldFile{
			{Name: "Package.swift", Content: fmt.Sprintf(`// swift-tools-version:5.9
import PackageDescription
let package = Package(name: %q, targets: [.executableTarget(name: %q, path: "Sources")])
`, name, name)},
			{Name: "Sources/main.swift", Content: fmt.Sprintf(`// %s
print("Hello from %s")
`, name, name)},
		}
	case "kotlin":
		return []scaffoldFile{
			{Name: "build.gradle.kts", Content: `plugins { kotlin("jvm") version "1.9.0" }
group = "com.example"; version = "0.1.0"
`},
			{Name: "src/main/kotlin/Main.kt", Content: fmt.Sprintf("fun main() { println(\"Hello from %s\") }\n", name)},
		}
	case "go-binary":
		return []scaffoldFile{
			{Name: "azure-pipelines.yml", Content: fmt.Sprintf(`# CI pipeline for %s — generated by pipeline_init (go-binary stack)
trigger:
  branches:
    include: [dev, staging, main]
  paths:
    exclude: ['*.md', 'obsidian-vault/**']

pool:
  vmImage: ubuntu-latest

jobs:
  - job: go_build
    displayName: Build & Validate
    steps:
      - task: GoTool@0
        inputs: {version: '1.22'}
      - script: go build -mod=mod ./...
        displayName: go build
      - script: go vet -mod=mod ./...
        displayName: go vet
      - script: go test -mod=mod -count=1 ./...
        displayName: go test
`, name)},
			{Name: "build.sh", Content: fmt.Sprintf(`#!/usr/bin/env bash
# build.sh — cross-platform Go binary builder for %s
set -euo pipefail
VERSION="${1:-dev}"
for GOOS in darwin linux windows; do
  for GOARCH in amd64 arm64; do
    [[ "$GOOS" == "windows" && "$GOARCH" == "arm64" ]] && continue
    OUT="dist/$GOOS-$GOARCH/%s"
    [[ "$GOOS" == "windows" ]] && OUT="$OUT.exe"
    mkdir -p "$(dirname "$OUT")"
    CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH \
      go build -mod=mod -trimpath \
        -ldflags="-s -w -X main.version=$VERSION" \
        -o "$OUT" ./cmd/%s/...
    echo "  built: $OUT"
  done
done
`, name, name, name)},
			{Name: "Makefile", Content: fmt.Sprintf(`# Makefile — %s
VERSION ?= dev

build:
	./build.sh $(VERSION)

test:
	go test -mod=mod -count=1 ./...

vet:
	go vet -mod=mod ./...

package:
	./scripts/package.sh --version $(VERSION)

dry-run: package
	packaging/render.sh && packaging/render_test.sh

.PHONY: build test vet package dry-run
`, name)},
		}
	default: // typescript-app
		return []scaffoldFile{
			{Name: "package.json", Content: fmt.Sprintf(`{"name":%q,"version":"0.1.0","scripts":{"build":"tsc","start":"node dist/index.js","test":"jest"}}`, name)},
			{Name: "tsconfig.json", Content: `{"compilerOptions":{"target":"ES2020","module":"commonjs","outDir":"dist","strict":true}}`},
			{Name: "src/index.ts", Content: fmt.Sprintf("// %s application entry point\n", name)},
		}
	}
}

func (h *PipelineHandlers) handleVersionBump(w http.ResponseWriter, r *http.Request) {
	var req pipelineVersionBumpReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.PipelineID) == "" {
		writeError(w, http.StatusBadRequest, "pipeline_id is required")
		return
	}
	if strings.TrimSpace(req.NewVersion) == "" {
		writeError(w, http.StatusBadRequest, "new_version is required")
		return
	}
	result, err := h.svc.BumpVersion(req.PipelineID, req.NewVersion)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := pipelineVersionBumpResp{Pipeline: result}
	if req.WorkspaceDir != "" {
		stack := req.Stack
		if stack == "" {
			stack = "typescript-app"
		}
		path, updated, ferr := writeVersionFile(req.WorkspaceDir, stack, req.NewVersion)
		if ferr != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("version file write: %v", ferr))
			return
		}
		resp.FileUpdated = updated
		resp.Path = path
	}
	writeJSON(w, http.StatusOK, resp)
}

// writeVersionFile updates the version string in the stack-appropriate file.
// Returns the relative path written (or "" if the stack has no version file).
func writeVersionFile(workspaceDir, stack, version string) (relPath string, updated bool, err error) {
	type versionTarget struct {
		file    string
		pattern *regexp.Regexp
		replace func(string) string
	}

	verQ := regexp.QuoteMeta(version)
	_ = verQ

	targets := map[string]versionTarget{
		"typescript-app": {
			file:    "package.json",
			pattern: regexp.MustCompile(`"version"\s*:\s*"[^"]*"`),
			replace: func(_ string) string { return fmt.Sprintf(`"version": %q`, version) },
		},
		"typescript-lib": {
			file:    "package.json",
			pattern: regexp.MustCompile(`"version"\s*:\s*"[^"]*"`),
			replace: func(_ string) string { return fmt.Sprintf(`"version": %q`, version) },
		},
		"python": {
			file:    "pyproject.toml",
			pattern: regexp.MustCompile(`(?m)^version\s*=\s*"[^"]*"`),
			replace: func(_ string) string { return fmt.Sprintf("version = %q", version) },
		},
		"kotlin": {
			file:    "build.gradle.kts",
			pattern: regexp.MustCompile(`(?m)^version\s*=\s*"[^"]*"`),
			replace: func(_ string) string { return fmt.Sprintf("version = %q", version) },
		},
	}

	t, ok := targets[stack]
	if !ok {
		return "", false, nil // swift and unknowns: no version file
	}

	path := filepath.Join(workspaceDir, t.file)
	data, rerr := os.ReadFile(path) //nolint:gosec
	if rerr != nil {
		return "", false, rerr
	}
	updated_content := t.pattern.ReplaceAllStringFunc(string(data), t.replace)
	if updated_content == string(data) {
		return t.file, false, nil // no change — pattern not found
	}
	if werr := os.WriteFile(path, []byte(updated_content), 0o600); werr != nil {
		return "", false, werr
	}
	return t.file, true, nil
}
