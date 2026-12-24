package icghttp

import (
	"context"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGGraphTestSvc is the graph-test sub-interface consumed by ICGGraphTestHandlers.
type ICGGraphTestSvc interface {
	TestGraph(ctx context.Context, workspaceID, env string) (icgapp.GraphTestResult, error)
}

// ICGGraphTestHandlers wires the W5-1 icg.test-graph tool into the HTTP mux.
type ICGGraphTestHandlers struct {
	svc    ICGGraphTestSvc
	bootWS string
}

func NewICGGraphTestHandlers(svc ICGGraphTestSvc, bootWS string) *ICGGraphTestHandlers {
	return &ICGGraphTestHandlers{svc: svc, bootWS: bootWS}
}

func (h *ICGGraphTestHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.test-graph", h.handleTestGraph)
}

type graphTestReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGGraphTestHandlers) handleTestGraph(w http.ResponseWriter, r *http.Request) {
	var req graphTestReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	result, err := h.svc.TestGraph(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), req.Env)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
