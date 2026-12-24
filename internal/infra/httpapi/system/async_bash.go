package syshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	apppty "github.com/samuraisatoshi/ukar/internal/app/pty"
)

// AsyncBashHandlers exposes background bash execution over HTTP.
type AsyncBashHandlers struct {
	svc         *apppty.AsyncBashService
	workspaceID string // boot-time default; overridden per-request by X-Ukar-Workspace
}

func NewAsyncBashHandlers(svc *apppty.AsyncBashService, workspaceID string) *AsyncBashHandlers {
	return &AsyncBashHandlers{svc: svc, workspaceID: workspaceID}
}

// effectiveWS returns the workspace bound to this request.
func (h *AsyncBashHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.workspaceID
}

// resolveWS returns reqWorkspaceID when the caller supplied it explicitly in
// the request body (CD-BASH-ASYNC-WS-MISMATCH) — letting a caller poll a job
// by the exact workspace_id it used at submit time, regardless of what the
// session's X-Ukar-Workspace header currently resolves to. Falls back to
// effectiveWS(r) when the body didn't specify one, preserving prior behavior.
func (h *AsyncBashHandlers) resolveWS(r *http.Request, reqWorkspaceID string) string {
	if reqWorkspaceID != "" {
		return reqWorkspaceID
	}
	return h.effectiveWS(r)
}

func (h *AsyncBashHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.bash-async", h.handleSubmit)
	mux.HandleFunc("POST /tools/workspace.bash-status", h.handleStatus)
	mux.HandleFunc("POST /tools/workspace.bash-output", h.handleOutput)
	mux.HandleFunc("POST /tools/workspace.bash-cancel", h.handleCancel)
	mux.HandleFunc("POST /tools/workspace.bash-list", h.handleList)
}

type bashAsyncReq struct {
	WorkspaceID string `json:"workspace_id"`
	Command     string `json:"command"`
	Env         string `json:"env"`
	Workdir     string `json:"workdir"`
}

func (h *AsyncBashHandlers) handleSubmit(w http.ResponseWriter, r *http.Request) {
	var req bashAsyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Command == "" {
		httputil.WriteError(w, http.StatusBadRequest, "command is required")
		return
	}
	jobID, err := h.svc.Submit(req.WorkspaceID, req.Command, req.Env, req.Workdir)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "status": "started"})
}

type jobIDReq struct {
	JobID       string `json:"job_id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func (h *AsyncBashHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req jobIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := h.resolveWS(r, req.WorkspaceID)
	job, err := h.svc.Status(req.JobID)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	// Workspace isolation: reject cross-workspace access (treat as not found).
	if ws != "" && job.WorkspaceID != "" && job.WorkspaceID != ws {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"job_id":       job.JobID,
		"workspace_id": job.WorkspaceID,
		"status":       string(job.Status),
		"exit_code":    job.ExitCode,
		"log_path":     job.LogPath,
		"started_at":   job.StartedAt,
		"finished_at":  job.FinishedAt,
	})
}

type outputReq struct {
	JobID       string `json:"job_id"`
	Lines       int    `json:"lines"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func (h *AsyncBashHandlers) handleOutput(w http.ResponseWriter, r *http.Request) {
	var req outputReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := h.resolveWS(r, req.WorkspaceID)
	// Validate workspace ownership before returning output.
	job, err := h.svc.Status(req.JobID)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	if ws != "" && job.WorkspaceID != "" && job.WorkspaceID != ws {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}
	lines, truncated, err := h.svc.Output(req.JobID, req.Lines)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"lines": lines, "truncated": truncated})
}

type cancelReq struct {
	JobIDs      []string `json:"job_ids"`
	WorkspaceID string   `json:"workspace_id,omitempty"`
}

func (h *AsyncBashHandlers) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.JobIDs) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "job_ids is required")
		return
	}
	ws := h.resolveWS(r, req.WorkspaceID)
	// Filter out job IDs that don't belong to the effective workspace.
	// Cross-workspace job IDs are silently moved to notFound (same as unknown IDs).
	var scopedIDs []string
	notFoundFromWS := make([]string, 0)
	if ws != "" {
		for _, id := range req.JobIDs {
			job, err := h.svc.Status(id)
			if err != nil {
				notFoundFromWS = append(notFoundFromWS, id)
				continue
			}
			if job.WorkspaceID != "" && job.WorkspaceID != ws {
				notFoundFromWS = append(notFoundFromWS, id)
				continue
			}
			scopedIDs = append(scopedIDs, id)
		}
	} else {
		scopedIDs = req.JobIDs
	}
	cancelled, notFound := h.svc.Cancel(scopedIDs)
	notFound = append(notFound, notFoundFromWS...)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"cancelled": cancelled, "not_found": notFound})
}

type listReq struct {
	WorkspaceID string `json:"workspace_id"`
	Limit       int    `json:"limit"`
}

func (h *AsyncBashHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req listReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	jobs, err := h.svc.List(req.WorkspaceID, req.Limit)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, map[string]any{
			"job_id":       j.JobID,
			"workspace_id": j.WorkspaceID,
			"command":      j.Command,
			"status":       string(j.Status),
			"started_at":   j.StartedAt,
			"finished_at":  j.FinishedAt,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"jobs": out, "total": len(out)})
}
