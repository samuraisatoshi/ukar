package icghttp

import (
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.discover (W3 — EP-112 live discovery) ────────────────────────────

type discoverReq struct {
	Provider    string   `json:"provider"`
	Project     string   `json:"project"`
	Env         string   `json:"env"`
	Types       []string `json:"types"`
	DryRun      bool     `json:"dry_run"`
	WorkspaceID string   `json:"workspace_id"`
}

func (h *ICGHandlers) handleDiscover(w http.ResponseWriter, r *http.Request) {
	var req discoverReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	result, err := h.svc.Discover(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Provider, req.Project, req.Env, req.Types, req.DryRun)
	if err != nil {
		httputil.WriteError(w, discoverErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// discoverErr classifies discovery failures: unsupported provider, missing
// params and missing cloud credentials are client-side (400); else 500.
func discoverErr(err error) int {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "unsupported provider"),
		strings.Contains(msg, "is required"),
		strings.Contains(msg, "credentials not found"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
