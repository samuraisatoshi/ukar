package icghttp

import (
	"context"
	"errors"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGDriftSvc is the drift sub-interface consumed by ICGDriftHandlers.
type ICGDriftSvc interface {
	TestDrift(ctx context.Context, workspaceID, env string, types []string) (icgapp.DriftResult, error)
}

// ICGDriftHandlers wires the W5-3 icg.test-drift tool into the HTTP mux.
type ICGDriftHandlers struct {
	svc    ICGDriftSvc
	bootWS string
}

func NewICGDriftHandlers(svc ICGDriftSvc, bootWS string) *ICGDriftHandlers {
	return &ICGDriftHandlers{svc: svc, bootWS: bootWS}
}

func (h *ICGDriftHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.test-drift", h.handleTestDrift)
}

type driftReq struct {
	Env         string   `json:"env"`
	Types       []string `json:"types,omitempty"`
	WorkspaceID string   `json:"workspace_id"`
}

func (h *ICGDriftHandlers) handleTestDrift(w http.ResponseWriter, r *http.Request) {
	var req driftReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	result, err := h.svc.TestDrift(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), req.Env, req.Types)
	if err != nil {
		switch {
		case errors.Is(err, icgapp.ErrNoGCPCredentials):
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
