package icghttp


import (
	"context"
	"errors"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGDeployScriptSvc is the sub-interface consumed by ICGDeployScriptHandlers.
type ICGDeployScriptSvc interface {
	DeployScriptGen(ctx context.Context, workspaceID, env string, format icgapp.DeployFormat) (icgapp.DeployScriptResult, error)
}

// ICGDeployScriptHandlers wires the W4-4 deploy-script-gen tool into the HTTP mux.
type ICGDeployScriptHandlers struct {
	svc    ICGDeployScriptSvc
	bootWS string
}

func NewICGDeployScriptHandlers(svc ICGDeployScriptSvc, bootWS string) *ICGDeployScriptHandlers {
	return &ICGDeployScriptHandlers{svc: svc, bootWS: bootWS}
}

func (h *ICGDeployScriptHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.deploy-script-gen", h.handleDeployScriptGen)
}

type deployScriptReq struct {
	Env         string `json:"env"`
	Format      string `json:"output_format"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGDeployScriptHandlers) handleDeployScriptGen(w http.ResponseWriter, r *http.Request) {
	var req deployScriptReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	if req.Format == "" {
		req.Format = "cloudbuild"
	}
	result, err := h.svc.DeployScriptGen(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), req.Env, icgapp.DeployFormat(req.Format))
	if err != nil {
		if errors.Is(err, icgapp.ErrInvalidFormat) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, result)
}

