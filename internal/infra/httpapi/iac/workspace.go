package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// IaC workspace handlers manage named scoped directories for isolated Terraform
// state. Each workspace is a subdirectory under a workspace_root containing a
// workspace.json metadata file.  An .active-workspace file in workspace_root
// tracks the currently selected workspace.

type iacWorkspaceMeta struct {
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	Active    bool   `json:"active,omitempty"`
}

// ---------------------------------------------------------------------------
// iac.workspace-new
// ---------------------------------------------------------------------------

type iacWorkspaceNewReq struct {
	WorkspaceRoot string `json:"workspace_root"`
	Name          string `json:"name"`
}

func (h *IaCHandlers) handleWorkspaceNew(w http.ResponseWriter, r *http.Request) {
	var req iacWorkspaceNewReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceRoot == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_root and name are required")
		return
	}

	dir := filepath.Join(req.WorkspaceRoot, req.Name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir workspace: %v", err))
		return
	}

	meta := iacWorkspaceMeta{Name: req.Name, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := writeWorkspaceMeta(dir, meta); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, meta)
}

// ---------------------------------------------------------------------------
// iac.workspace-list
// ---------------------------------------------------------------------------

type iacWorkspaceListReq struct {
	WorkspaceRoot string `json:"workspace_root"`
}

type iacWorkspaceListResp struct {
	Workspaces []iacWorkspaceMeta `json:"workspaces"`
}

func (h *IaCHandlers) handleWorkspaceList(w http.ResponseWriter, r *http.Request) {
	var req iacWorkspaceListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceRoot == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_root is required")
		return
	}

	active := readActiveWorkspace(req.WorkspaceRoot)
	entries, err := os.ReadDir(req.WorkspaceRoot)
	if err != nil {
		if os.IsNotExist(err) {
			httputil.WriteError(w, http.StatusNotFound, "workspace_root not found: "+req.WorkspaceRoot)
		} else {
			httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("read workspace_root: %v", err))
		}
		return
	}
	workspaces := make([]iacWorkspaceMeta, 0)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		metaPath := filepath.Join(req.WorkspaceRoot, e.Name(), "workspace.json")
		data, err := os.ReadFile(metaPath) //nolint:gosec
		if err != nil {
			continue
		}
		var meta iacWorkspaceMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		meta.Active = (meta.Name == active)
		workspaces = append(workspaces, meta)
	}
	httputil.WriteJSON(w, http.StatusOK, iacWorkspaceListResp{Workspaces: workspaces})
}

// ---------------------------------------------------------------------------
// iac.workspace-select
// ---------------------------------------------------------------------------

type iacWorkspaceSelectReq struct {
	WorkspaceRoot string `json:"workspace_root"`
	Name          string `json:"name"`
}

type iacWorkspaceSelectResp struct {
	Selected bool   `json:"selected"`
	Name     string `json:"name"`
}

func (h *IaCHandlers) handleWorkspaceSelect(w http.ResponseWriter, r *http.Request) {
	var req iacWorkspaceSelectReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceRoot == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_root and name are required")
		return
	}

	dir := filepath.Join(req.WorkspaceRoot, req.Name)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		httputil.WriteError(w, http.StatusNotFound, "workspace not found: "+req.Name)
		return
	}

	activePath := filepath.Join(req.WorkspaceRoot, ".active-workspace")
	if err := os.WriteFile(activePath, []byte(req.Name), 0o600); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("write active-workspace: %v", err))
		return
	}
	httputil.WriteJSON(w, http.StatusOK, iacWorkspaceSelectResp{Selected: true, Name: req.Name})
}

// ---------------------------------------------------------------------------
// iac.workspace-delete
// ---------------------------------------------------------------------------

type iacWorkspaceDeleteReq struct {
	WorkspaceRoot string `json:"workspace_root"`
	Name          string `json:"name"`
}

type iacWorkspaceDeleteResp struct {
	Deleted bool   `json:"deleted"`
	Name    string `json:"name"`
}

func (h *IaCHandlers) handleWorkspaceDelete(w http.ResponseWriter, r *http.Request) {
	var req iacWorkspaceDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceRoot == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_root and name are required")
		return
	}

	dir := filepath.Join(req.WorkspaceRoot, req.Name)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		httputil.WriteError(w, http.StatusNotFound, "workspace not found: "+req.Name)
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("delete workspace: %v", err))
		return
	}
	// Clear active pointer if it was the deleted workspace.
	if readActiveWorkspace(req.WorkspaceRoot) == req.Name {
		_ = os.Remove(filepath.Join(req.WorkspaceRoot, ".active-workspace"))
	}
	httputil.WriteJSON(w, http.StatusOK, iacWorkspaceDeleteResp{Deleted: true, Name: req.Name})
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func writeWorkspaceMeta(dir string, meta iacWorkspaceMeta) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "workspace.json"), data, 0o600)
}

func readActiveWorkspace(root string) string {
	data, err := os.ReadFile(filepath.Join(root, ".active-workspace")) //nolint:gosec
	if err != nil {
		return ""
	}
	return string(data)
}
