package deployhttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ---------------------------------------------------------------------------
// Pipeline request types + handlers
// ---------------------------------------------------------------------------

type pipelineInitReq struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	Version string `json:"version"`
	Env     string `json:"env"`
}

func (h *DeployHandlers) handlePipelineInit(w http.ResponseWriter, r *http.Request) {
	var req pipelineInitReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and service are required")
		return
	}
	p, err := h.d.Pipeline.Init(r.Context(), req.ID, req.Service, req.Version, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *DeployHandlers) handlePipelinePromote(w http.ResponseWriter, r *http.Request) {
	var req deployIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	p, err := h.d.Pipeline.Promote(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *DeployHandlers) handlePipelineRollback(w http.ResponseWriter, r *http.Request) {
	var req deployIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	p, err := h.d.Pipeline.Rollback(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *DeployHandlers) handlePipelineRetry(w http.ResponseWriter, r *http.Request) {
	var req deployIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	p, err := h.d.Pipeline.Retry(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *DeployHandlers) handlePipelineStatus(w http.ResponseWriter, r *http.Request) {
	var req deployIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	p, err := h.d.Pipeline.Status(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *DeployHandlers) handlePipelineHistory(w http.ResponseWriter, r *http.Request) {
	var req deployIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	events, err := h.d.Pipeline.History(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, events)
}
