package icghttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.env-workspace-link ────────────────────────────────────────────────────

type envWorkspaceLinkReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleEnvWorkspaceLink(w http.ResponseWriter, r *http.Request) {
	var req envWorkspaceLinkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" || req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env and workspace_id are required")
		return
	}
	if err := h.svc.LinkEnvWorkspace(r.Context(), req.Env, req.WorkspaceID); err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "env": req.Env, "workspace_id": req.WorkspaceID})
}

// ─── icg.snapshot-export ───────────────────────────────────────────────────────

type snapshotExportReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleSnapshotExport(w http.ResponseWriter, r *http.Request) {
	var req snapshotExportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	result, err := h.svc.ExportSnapshot(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ─── icg.snapshot-restore ──────────────────────────────────────────────────────

type snapshotRestoreReq struct {
	Env         string `json:"env"`
	DryRun      bool   `json:"dry_run"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	var req snapshotRestoreReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	result, err := h.svc.RestoreSnapshotFromGit(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env, req.DryRun)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
