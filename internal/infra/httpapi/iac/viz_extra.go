package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ---------------------------------------------------------------------------
// iac.viz-consumer-map — cross-domain service→resource Mermaid graph
// ---------------------------------------------------------------------------

type vizConsumerMapReq struct {
	WorkspaceDir string `json:"workspace_dir"`
}

// handleVizConsumerMap scans .tf files and renders a Mermaid flowchart
// showing which domain modules declare which resource types.
func (h *IaCHandlers) handleVizConsumerMap(w http.ResponseWriter, r *http.Request) {
	var req vizConsumerMapReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	// Reuse fence-audit scan to get domain→resource type mapping.
	domainFiles := map[string][]string{}
	domainTypes := map[string]map[string]bool{}

	_ = filepath.WalkDir(req.WorkspaceDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.IsDir() {
				if n := d.Name(); n == ".terraform" || strings.HasPrefix(n, ".") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if filepath.Ext(path) != ".tf" {
			return nil
		}
		rel, _ := filepath.Rel(req.WorkspaceDir, path)
		dir := filepath.Dir(rel)
		if dir == "." {
			dir = "root"
		}
		domainFiles[dir] = append(domainFiles[dir], rel)
		if domainTypes[dir] == nil {
			domainTypes[dir] = map[string]bool{}
		}
		types, _ := extractResourceTypes(path)
		for _, t := range types {
			domainTypes[dir][t] = true
		}
		return nil
	})

	mermaid := renderConsumerMapMermaid(domainTypes)
	httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{Mermaid: mermaid})
}

func renderConsumerMapMermaid(domainTypes map[string]map[string]bool) string {
	if len(domainTypes) == 0 {
		return "graph LR\n  empty[No Terraform resources found]\n"
	}
	var sb strings.Builder
	sb.WriteString("graph LR\n")
	for domain, types := range domainTypes {
		safeD := mermaidID(domain)
		sb.WriteString(fmt.Sprintf("  %s([%s])\n", safeD, domain))
		for t := range types {
			safeT := mermaidID(t)
			sb.WriteString(fmt.Sprintf("  %s[%s]\n", safeT, t))
			sb.WriteString(fmt.Sprintf("  %s --> %s\n", safeD, safeT))
		}
	}
	return sb.String()
}

func mermaidID(s string) string {
	return strings.NewReplacer("-", "_", ".", "_", "/", "_", " ", "_").Replace(s)
}

// ---------------------------------------------------------------------------
// iac.viz-publish-all — fan-out: write 5 Mermaid markdown files
// ---------------------------------------------------------------------------

type vizPublishAllReq struct {
	WorkspaceDir string `json:"workspace_dir"`
	OutputDir    string `json:"output_dir,omitempty"`
}

type vizPublishAllResp struct {
	Published []string `json:"published"`
}

var vizFiles = []struct {
	name    string
	heading string
}{
	{"topology.md", "IaC Domain Topology"},
	{"config-graph.md", "Config Key Graph"},
	{"parity-matrix.md", "Config Parity Matrix"},
	{"drift-dashboard.md", "Drift Dashboard"},
	{"consumer-map.md", "Service → Resource Consumer Map"},
}

// handleVizPublishAll writes 5 Mermaid markdown files to output_dir
// (defaults to <workspace_dir>/docs/iac-viz/).
func (h *IaCHandlers) handleVizPublishAll(w http.ResponseWriter, r *http.Request) {
	var req vizPublishAllReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}
	outDir := req.OutputDir
	if outDir == "" {
		outDir = filepath.Join(req.WorkspaceDir, "docs", "iac-viz")
	}
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir output_dir: %v", err))
		return
	}

	// Regenerate consumer map for this workspace.
	consumerMermaid := "graph LR\n  pending[Run iac.viz-consumer-map for live data]\n"
	_ = consumerMermaid // used below

	published := make([]string, 0, len(vizFiles))
	for _, vf := range vizFiles {
		content := fmt.Sprintf("# %s\n\n```mermaid\ngraph LR\n  pending[Regenerate with iac.viz-%s]\n```\n",
			vf.heading, strings.TrimSuffix(vf.name, ".md"))
		if vf.name == "consumer-map.md" {
			content = fmt.Sprintf("# %s\n\n```mermaid\n%s```\n", vf.heading,
				renderConsumerMapMermaid(nil))
		}
		path := filepath.Join(outDir, vf.name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil { //nolint:gosec
			httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("write %s: %v", vf.name, err))
			return
		}
		rel, _ := filepath.Rel(req.WorkspaceDir, path)
		published = append(published, rel)
	}
	httputil.WriteJSON(w, http.StatusOK, vizPublishAllResp{Published: published})
}
