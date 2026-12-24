package icghttp

import (
	"context"
	"errors"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGGeneratedTestSvc is the generated-test sub-interface consumed by ICGGeneratedTestHandlers.
type ICGGeneratedTestSvc interface {
	TestGenerated(ctx context.Context, workspaceID, env string) (icgapp.GeneratedTestResult, error)
}

// ICGGeneratedTestHandlers wires the W5-2 icg.test-generated tool into the HTTP mux.
type ICGGeneratedTestHandlers struct {
	svc    ICGGeneratedTestSvc
	bootWS string
}

func NewICGGeneratedTestHandlers(svc ICGGeneratedTestSvc, bootWS string) *ICGGeneratedTestHandlers {
	return &ICGGeneratedTestHandlers{svc: svc, bootWS: bootWS}
}

func (h *ICGGeneratedTestHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.test-generated", h.handleTestGenerated)
}

type generatedTestReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGGeneratedTestHandlers) handleTestGenerated(w http.ResponseWriter, r *http.Request) {
	var req generatedTestReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	result, err := h.svc.TestGenerated(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), req.Env)
	if err != nil {
		switch {
		case errors.Is(err, icgapp.ErrNoPriorCompile):
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, icgapp.ErrStaleArtifacts):
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
