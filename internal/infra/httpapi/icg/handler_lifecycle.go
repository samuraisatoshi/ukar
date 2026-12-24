package icghttp

import (
	"net/http"
	"strings"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.lifecycle-next (W7 — EP-112 wizard decision engine) ──────────────────

type lifecycleNextReq struct {
	Env    string `json:"env"`
	Intent string `json:"intent"`
	// Optional drift facts from a prior icg.test-drift; presence marks drift as
	// assessed so the engine can decide apply vs done.
	DriftMissingInGCP      *int   `json:"drift_missing_in_gcp"`
	DriftUndeclaredInGraph *int   `json:"drift_undeclared_in_graph"`
	WorkspaceID            string `json:"workspace_id"`
}

func (h *ICGHandlers) handleLifecycleNext(w http.ResponseWriter, r *http.Request) {
	var req lifecycleNextReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}

	var drift icgapp.DriftFacts
	if req.DriftMissingInGCP != nil || req.DriftUndeclaredInGraph != nil {
		drift.Assessed = true
		if req.DriftMissingInGCP != nil {
			drift.MissingInGCP = *req.DriftMissingInGCP
		}
		if req.DriftUndeclaredInGraph != nil {
			drift.UndeclaredInGraph = *req.DriftUndeclaredInGraph
		}
	}

	action, err := h.svc.LifecycleNext(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env, req.Intent, drift)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "is required") {
			status = http.StatusBadRequest
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, action)
}
