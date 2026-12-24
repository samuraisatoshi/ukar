package icghttp

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.import-from-state (W0 — EP-112 discovery) ────────────────────────────

type importFromStateReq struct {
	Source      string `json:"source"`
	Path        string `json:"path"`
	Env         string `json:"env"`
	DryRun      bool   `json:"dry_run"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleImportFromState(w http.ResponseWriter, r *http.Request) {
	var req importFromStateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Source == "" || req.Path == "" || req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "source, path, env are required")
		return
	}
	result, err := h.svc.ImportFromState(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Source, req.Path, req.Env, req.DryRun)
	if err != nil {
		httputil.WriteError(w, importErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// importErr classifies import failures: a missing source file is a client-side
// 404, a bad source/parse is a 400, and everything else is a 500.
func importErr(err error) int {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return http.StatusNotFound
	case strings.Contains(err.Error(), "unknown source"),
		strings.Contains(err.Error(), "is required"),
		strings.Contains(err.Error(), "invalid terraform state JSON"),
		strings.Contains(err.Error(), "invalid CAI NDJSON"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
