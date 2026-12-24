package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
)

// ADOPipelineHandlers serves the 7 azure-pipeline-* MCP tool endpoints.
type ADOPipelineHandlers struct{ client adoops.ADOOpsClient }

// NewADOPipelineHandlers constructs handlers backed by client.
func NewADOPipelineHandlers(client adoops.ADOOpsClient) *ADOPipelineHandlers {
	return &ADOPipelineHandlers{client: client}
}

// Register attaches pipeline endpoints to mux.
func (h *ADOPipelineHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/azure-pipeline-trigger", h.handleTrigger)
	mux.HandleFunc("POST /tools/azure-pipeline-get", h.handleGet)
	mux.HandleFunc("POST /tools/azure-pipeline-list", h.handleList)
	mux.HandleFunc("POST /tools/azure-pipeline-history", h.handleHistory)
	mux.HandleFunc("POST /tools/azure-pipeline-cancel", h.handleCancel)
	mux.HandleFunc("POST /tools/azure-pipeline-retry", h.handleRetry)
	mux.HandleFunc("POST /tools/azure-pipeline-status", h.handleStatus)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type pipelineTriggerReq struct {
	ProjectID  string            `json:"project_id"`
	PipelineID int               `json:"pipeline_id"`
	Branch     string            `json:"branch"`
	Params     map[string]string `json:"params"`
}

type pipelineRunReq struct {
	ProjectID  string `json:"project_id"`
	PipelineID int    `json:"pipeline_id"`
	RunID      int    `json:"run_id"`
}

type pipelineListReq struct {
	ProjectID string `json:"project_id"`
}

type pipelineHistoryReq struct {
	ProjectID  string `json:"project_id"`
	PipelineID int    `json:"pipeline_id"`
	Top        int    `json:"top"`
	Branch     string `json:"branch"`
}

type pipelineCancelReq struct {
	ProjectID string `json:"project_id"`
	RunID     int    `json:"run_id"`
}

type pipelineRetryReq struct {
	ProjectID  string `json:"project_id"`
	PipelineID int    `json:"pipeline_id"`
	Branch     string `json:"branch"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *ADOPipelineHandlers) handleTrigger(w http.ResponseWriter, r *http.Request) {
	var req pipelineTriggerReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PipelineID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id and pipeline_id are required")
		return
	}
	run, err := h.client.TriggerPipeline(r.Context(), req.ProjectID, req.PipelineID, req.Branch, req.Params)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"ack": true, "run_id": run.ID, "state": string(run.State)})
}

func (h *ADOPipelineHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req pipelineRunReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PipelineID == 0 || req.RunID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, pipeline_id and run_id are required")
		return
	}
	run, err := h.client.GetPipelineRun(r.Context(), req.ProjectID, req.PipelineID, req.RunID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *ADOPipelineHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req pipelineListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id is required")
		return
	}
	pipelines, err := h.client.ListPipelines(r.Context(), req.ProjectID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"pipelines": pipelines, "count": len(pipelines)})
}

func (h *ADOPipelineHandlers) handleHistory(w http.ResponseWriter, r *http.Request) {
	var req pipelineHistoryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PipelineID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id and pipeline_id are required")
		return
	}
	top := req.Top
	if top <= 0 {
		top = 20
	}
	runs, err := h.client.ListPipelineRuns(r.Context(), req.ProjectID, req.PipelineID,
		adoops.PipelineRunFilter{Top: top, Branch: req.Branch})
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs, "count": len(runs)})
}

func (h *ADOPipelineHandlers) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req pipelineCancelReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.RunID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id and run_id are required")
		return
	}
	run, err := h.client.CancelPipelineRun(r.Context(), req.ProjectID, req.RunID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *ADOPipelineHandlers) handleRetry(w http.ResponseWriter, r *http.Request) {
	var req pipelineRetryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PipelineID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id and pipeline_id are required")
		return
	}
	run, err := h.client.RetryPipeline(r.Context(), req.ProjectID, req.PipelineID, req.Branch)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"ack": true, "run_id": run.ID, "state": string(run.State)})
}

// handleStatus returns a slim status snapshot (state + result + timing only).
// It reuses GetPipelineRun but omits URL to keep polling responses minimal.
func (h *ADOPipelineHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req pipelineRunReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PipelineID == 0 || req.RunID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, pipeline_id and run_id are required")
		return
	}
	run, err := h.client.GetPipelineRun(r.Context(), req.ProjectID, req.PipelineID, req.RunID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"id":            run.ID,
		"pipeline_id":   run.PipelineID,
		"pipeline_name": run.PipelineName,
		"run_name":      run.RunName,
		"state":         run.State,
		"result":        run.Result,
		"created_date":  run.CreatedDate,
		"finished_date": run.FinishedDate,
	})
}
