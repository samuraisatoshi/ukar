package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/infra/azuredevops"
)

// ── ado.comments-list ─────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handleCommentsList(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	var req struct {
		Org        string `json:"org"`
		Project    string `json:"project"`
		WorkItemID int    `json:"work_item_id"`
		SinceID    int    `json:"since_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkItemID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "work_item_id is required")
		return
	}
	result, err := h.comments.List(r.Context(), req.Org, req.Project, req.WorkItemID, req.SinceID)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── ado.comments-reply ────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handleCommentsReply(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req struct {
		Org        string `json:"org"`
		Project    string `json:"project"`
		WorkItemID int    `json:"work_item_id"`
		Text       string `json:"text"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkItemID == 0 || req.Text == "" {
		httputil.WriteError(w, http.StatusBadRequest, "work_item_id and text are required")
		return
	}
	if err := h.comments.Reply(r.Context(), req.Org, req.Project, req.WorkItemID, req.Text); err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"work_item_id": strconv.Itoa(req.WorkItemID),
		"ok":           true,
	})
}

// ── ado.board-setup ───────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handleBoardSetup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	var req struct {
		Project           string `json:"project"`
		Team              string `json:"team"`
		IncludeFormalSpec bool   `json:"include_formal_spec"`
		DryRun            bool   `json:"dry_run"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Project == "" || req.Team == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project and team are required")
		return
	}
	msg, err := h.board.SetupUkarColumns(r.Context(), req.Project, req.Team, req.IncludeFormalSpec, req.DryRun)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"result": msg})
}

// ADOSyncHandlers exposes Azure DevOps PR, comment, and board tools via MCP HTTP.
// Endpoints follow the convention POST /tools/ado.<operation>.
type ADOSyncHandlers struct {
	pr       *azuredevops.PRService
	comments *azuredevops.CommentsService
	board    *azuredevops.BoardService
}

// NewADOSyncHandlers constructs ADOSyncHandlers.
func NewADOSyncHandlers(pr *azuredevops.PRService, comments *azuredevops.CommentsService, board *azuredevops.BoardService) *ADOSyncHandlers {
	return &ADOSyncHandlers{pr: pr, comments: comments, board: board}
}

// Register attaches ADO sync endpoints to mux.
func (h *ADOSyncHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ado.pr-create", h.handlePRCreate)
	mux.HandleFunc("POST /tools/ado.pr-list", h.handlePRList)
	mux.HandleFunc("POST /tools/ado.pr-abandon", h.handlePRAbandon)
	mux.HandleFunc("POST /tools/ado.pr-merge", h.handlePRMerge)
	mux.HandleFunc("POST /tools/ado.pr-approve", h.handlePRApprove)
	mux.HandleFunc("POST /tools/ado.comments-list", h.handleCommentsList)
	mux.HandleFunc("POST /tools/ado.comments-reply", h.handleCommentsReply)
	mux.HandleFunc("POST /tools/ado.board-setup", h.handleBoardSetup)
}

// ── azure-pr-create ───────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handlePRCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var req azuredevops.PRCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" || req.SourceBranch == "" || req.TargetBranch == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title, source_branch, and target_branch are required")
		return
	}
	pr, err := h.pr.CreatePR(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, pr)
}

// ── azure-pr-list ─────────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handlePRList(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	var req azuredevops.PRListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Repository == "" {
		httputil.WriteError(w, http.StatusBadRequest, "repository is required")
		return
	}
	prs, err := h.pr.ListPRs(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"pull_requests": prs,
		"total":         len(prs),
	})
}

// ── azure-pr-abandon ──────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handlePRAbandon(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	var req struct {
		Org           string `json:"org"`
		Project       string `json:"project"`
		Repository    string `json:"repository"`
		PullRequestID int    `json:"pull_request_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Repository == "" || req.PullRequestID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "repository and pull_request_id are required")
		return
	}
	pr, err := h.pr.AbandonPR(r.Context(), req.Org, req.Project, req.Repository, req.PullRequestID)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, pr)
}

// ── azure-pr-merge ────────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handlePRMerge(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req azuredevops.PRMergeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Repository == "" || req.PullRequestID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "repository and pull_request_id are required")
		return
	}
	pr, err := h.pr.MergePR(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, pr)
}

// ── azure-pr-approve ──────────────────────────────────────────────────────────

func (h *ADOSyncHandlers) handlePRApprove(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	var req azuredevops.PRVoteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Repository == "" || req.PullRequestID == 0 || req.ReviewerEmail == "" {
		httputil.WriteError(w, http.StatusBadRequest, "repository, pull_request_id, and reviewer_email are required")
		return
	}
	msg, err := h.pr.SetReviewerVote(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{
		"message":         msg,
		"pull_request_id": strconv.Itoa(req.PullRequestID),
	})
}
