package icghttp

import (
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.resolve-config (W4 — EP-115 value-source derivation) ─────────────────

type resolveConfigReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleResolveConfig(w http.ResponseWriter, r *http.Request) {
	var req resolveConfigReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	res, err := h.svc.ResolveConfig(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "is required") {
			status = http.StatusBadRequest
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}
