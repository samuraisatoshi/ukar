package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	apppr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// AzureCommentHandlers exposes the azure-comment-* MCP tools over HTTP. Input
// validation happens at this boundary before delegating to CommentService.
type AzureCommentHandlers struct {
	svc *apppr.CommentService
}

// NewAzureCommentHandlers constructs AzureCommentHandlers.
func NewAzureCommentHandlers(svc *apppr.CommentService) *AzureCommentHandlers {
	return &AzureCommentHandlers{svc: svc}
}

// Register attaches the 4 comment tool endpoints to mux.
func (h *AzureCommentHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/azure-comment-add", h.handleAdd)
	mux.HandleFunc("POST /tools/azure-comment-list", h.handleList)
	mux.HandleFunc("POST /tools/azure-comment-resolve", h.handleResolve)
	mux.HandleFunc("POST /tools/azure-comment-delete", h.handleDelete)
}

type commentAddReq struct {
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	PRID         int    `json:"pr_id"`
	Content      string `json:"content"`
}

func (h *AzureCommentHandlers) handleAdd(w http.ResponseWriter, r *http.Request) {
	var req commentAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	thread, err := h.svc.Add(r.Context(), req.ProjectID, req.RepositoryID, req.PRID, req.Content)
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "thread_id": thread.ID})
}

type commentListReq struct {
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	PRID         int    `json:"pr_id"`
}

func (h *AzureCommentHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req commentListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	threads, err := h.svc.List(r.Context(), req.ProjectID, req.RepositoryID, req.PRID)
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"threads": threads, "count": len(threads)})
}

type commentResolveReq struct {
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	PRID         int    `json:"pr_id"`
	ThreadID     int    `json:"thread_id"`
	Status       string `json:"status"`
}

func (h *AzureCommentHandlers) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req commentResolveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	status := domain.CommentStatus(req.Status)
	if req.Status == "" {
		status = domain.CommentStatusFixed // resolving defaults to "fixed"
	}
	thread, err := h.svc.Resolve(r.Context(), req.ProjectID, req.RepositoryID, req.PRID, req.ThreadID, status)
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "thread_id": thread.ID})
}

type commentDeleteReq struct {
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	PRID         int    `json:"pr_id"`
	ThreadID     int    `json:"thread_id"`
	CommentID    int    `json:"comment_id"`
}

func (h *AzureCommentHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req commentDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := h.svc.Delete(r.Context(), req.ProjectID, req.RepositoryID, req.PRID, req.ThreadID, req.CommentID); err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "comment_id": req.CommentID})
}
