package icghttp


import (
	"context"
	"errors"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGPlanSvc is the plan sub-interface consumed by ICGPlanHandlers.
type ICGPlanSvc interface {
	PlanCodegen(ctx context.Context, workspaceID, sessionID, env string, forceDestroy bool, timeoutSec int) (icgapp.PlanResult, error)
}

// ICGPlanHandlers wires the W4-3 plan tool into the HTTP mux.
type ICGPlanHandlers struct {
	svc    ICGPlanSvc
	bootWS string
}

func NewICGPlanHandlers(svc ICGPlanSvc, bootWS string) *ICGPlanHandlers {
	return &ICGPlanHandlers{svc: svc, bootWS: bootWS}
}

func (h *ICGPlanHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.plan", h.handlePlan)
}

type planReq struct {
	Env          string `json:"env"`
	ForceDestroy bool   `json:"force_destroy"`
	TimeoutSec   int    `json:"timeout_sec"`
	WorkspaceID  string `json:"workspace_id"`
}

func (h *ICGPlanHandlers) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req planReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	sessionID := r.Header.Get("X-Ukar-Session-ID")
	result, err := h.svc.PlanCodegen(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), sessionID, req.Env, req.ForceDestroy, req.TimeoutSec)
	if err != nil {
		var planFailed *icgapp.ErrPlanFailed
		var planTimeout *icgapp.ErrPlanTimeout
		switch {
		case errors.Is(err, icgapp.ErrNoPriorCompile):
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, icgapp.ErrDestroyProtected):
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.As(err, &planFailed):
			httputil.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error":       planFailed.Error(),
				"plan_output": planFailed.Output,
			})
		case errors.As(err, &planTimeout):
			httputil.WriteJSON(w, http.StatusRequestTimeout, map[string]any{
				"error":       planTimeout.Error(),
				"plan_output": planTimeout.PartialOutput,
			})
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

