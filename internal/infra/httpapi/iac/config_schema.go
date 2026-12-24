package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ---------------------------------------------------------------------------
// iac.config-schema-init
// ---------------------------------------------------------------------------

type configSchemaInitReq struct {
	Domain       string   `json:"domain"`
	WorkspaceDir string   `json:"workspace_dir"`
	Keys         []string `json:"keys,omitempty"` // optional seed keys
}

type configSchemaResp struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
}

type schemaDoc struct {
	Domain string              `json:"domain"`
	Keys   map[string]schemaKey `json:"keys"`
}

type schemaKey struct {
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
	Mutable     bool   `json:"mutable"`
}

// handleConfigSchemaInit writes a skeleton schema JSON file for a domain.
func (h *IaCHandlers) handleConfigSchemaInit(w http.ResponseWriter, r *http.Request) {
	var req configSchemaInitReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Domain == "" {
		httputil.WriteError(w, http.StatusBadRequest, "domain is required")
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	keys := map[string]schemaKey{}
	for _, k := range req.Keys {
		keys[k] = schemaKey{Type: "string", Required: false, Mutable: false}
	}
	doc := schemaDoc{Domain: req.Domain, Keys: keys}
	data, _ := json.MarshalIndent(doc, "", "  ")

	schemaDir := filepath.Join(req.WorkspaceDir, ".iac")
	if err := os.MkdirAll(schemaDir, 0o750); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir .iac: %v", err))
		return
	}
	schemaPath := filepath.Join(schemaDir, req.Domain+".schema.json")
	if err := os.WriteFile(schemaPath, data, 0o600); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("write schema: %v", err))
		return
	}
	rel, _ := filepath.Rel(req.WorkspaceDir, schemaPath)
	httputil.WriteJSON(w, http.StatusOK, configSchemaResp{OK: true, Path: rel})
}

// ---------------------------------------------------------------------------
// iac.config-schema-sync
// ---------------------------------------------------------------------------

type configSchemaSyncReq struct {
	Domain       string            `json:"domain"`
	WorkspaceDir string            `json:"workspace_dir"`
	Config       map[string]string `json:"config,omitempty"` // runtime config to validate
}

type configSchemaSyncResp struct {
	OK     bool     `json:"ok"`
	Path   string   `json:"path"`
	Issues []string `json:"issues"`
}

// handleConfigSchemaSync reads the domain schema and validates a config map
// against it, returning missing required keys and unknown keys as issues.
func (h *IaCHandlers) handleConfigSchemaSync(w http.ResponseWriter, r *http.Request) {
	var req configSchemaSyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Domain == "" {
		httputil.WriteError(w, http.StatusBadRequest, "domain is required")
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	schemaPath := filepath.Join(req.WorkspaceDir, ".iac", req.Domain+".schema.json")
	data, err := os.ReadFile(schemaPath) //nolint:gosec
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, fmt.Sprintf("schema not found for domain %q — run config-schema-init first", req.Domain))
		return
	}
	var doc schemaDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "malformed schema file")
		return
	}

	var issues []string
	for key, meta := range doc.Keys {
		if meta.Required {
			if _, ok := req.Config[key]; !ok {
				issues = append(issues, fmt.Sprintf("missing required key: %q", key))
			}
		}
	}
	for key := range req.Config {
		if _, ok := doc.Keys[key]; !ok {
			issues = append(issues, fmt.Sprintf("unknown key not in schema: %q", key))
		}
	}
	if issues == nil {
		issues = []string{}
	}
	rel, _ := filepath.Rel(req.WorkspaceDir, schemaPath)
	httputil.WriteJSON(w, http.StatusOK, configSchemaSyncResp{OK: len(issues) == 0, Path: rel, Issues: issues})
}

// ---------------------------------------------------------------------------
// iac.config-dependency-map
// ---------------------------------------------------------------------------

type configDepMapReq struct {
	Domain       string `json:"domain"`
	WorkspaceDir string `json:"workspace_dir"`
}

// handleConfigDependencyMap reads the domain schema and renders a Mermaid
// graph of config keys grouped by mutability and requirement.
func (h *IaCHandlers) handleConfigDependencyMap(w http.ResponseWriter, r *http.Request) {
	var req configDepMapReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Domain == "" {
		httputil.WriteError(w, http.StatusBadRequest, "domain is required")
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	schemaPath := filepath.Join(req.WorkspaceDir, ".iac", req.Domain+".schema.json")
	data, err := os.ReadFile(schemaPath) //nolint:gosec
	if err != nil {
		// Return an empty graph rather than 404 so callers can render "no schema yet".
		httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{
			Mermaid: fmt.Sprintf("graph LR\n  no_schema[No schema for domain '%s']\n", req.Domain),
		})
		return
	}
	var doc schemaDoc
	_ = json.Unmarshal(data, &doc)

	mermaid := renderConfigDepMermaid(doc)
	httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{Mermaid: mermaid})
}

func renderConfigDepMermaid(doc schemaDoc) string {
	if len(doc.Keys) == 0 {
		return fmt.Sprintf("graph LR\n  empty[Domain '%s' has no config keys]\n", doc.Domain)
	}
	var sb strings.Builder
	sb.WriteString("graph LR\n")
	domID := mermaidID(doc.Domain)
	sb.WriteString(fmt.Sprintf("  %s([%s])\n", domID, doc.Domain))
	for k, meta := range doc.Keys {
		keyID := mermaidID(k)
		label := k
		if meta.Required {
			label += " *"
		}
		if meta.Mutable {
			label += " ~"
		}
		sb.WriteString(fmt.Sprintf("  %s[%s]\n", keyID, label))
		sb.WriteString(fmt.Sprintf("  %s --> %s\n", domID, keyID))
	}
	return sb.String()
}
