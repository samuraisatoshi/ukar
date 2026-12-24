package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"

	apppr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// GitGuardEvaluator is the exported interface for the workspace guard. It is
// satisfied by *wsapp.GitGuard in production and by test doubles in tests.
type GitGuardEvaluator interface {
	Evaluate(ctx context.Context, input wsapp.GuardInput) (wsapp.GuardResult, error)
}

// gitGuard is an unexported alias kept for internal handler code readability.
type gitGuard = GitGuardEvaluator

// AzurePRHandlers exposes the azure-pr-* MCP tools over HTTP. Workspace
// resolution and GitGuard invariant checks happen at this boundary before
// delegating to PRService. Input validation covers OWASP A03/A04.
type AzurePRHandlers struct {
	svc   *apppr.PRService
	guard gitGuard // nil disables workspace resolution (backward-compat only)
}

// NewAzurePRHandlers constructs AzurePRHandlers with a concrete *wsapp.GitGuard.
// guard may be nil for tests.
func NewAzurePRHandlers(svc *apppr.PRService, guard *wsapp.GitGuard) *AzurePRHandlers {
	if guard == nil {
		return &AzurePRHandlers{svc: svc, guard: nil}
	}
	return &AzurePRHandlers{svc: svc, guard: guard}
}

// NewAzurePRHandlersWithGuard constructs AzurePRHandlers from any
// GitGuardEvaluator, enabling test doubles without a real workspace repository.
func NewAzurePRHandlersWithGuard(svc *apppr.PRService, guard GitGuardEvaluator) *AzurePRHandlers {
	return &AzurePRHandlers{svc: svc, guard: guard}
}

// Register attaches the 7 pull request tool endpoints to mux.
func (h *AzurePRHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/azure-pr-create", h.handleCreate)
	mux.HandleFunc("POST /tools/azure-pr-get", h.handleGet)
	mux.HandleFunc("POST /tools/azure-pr-list", h.handleList)
	mux.HandleFunc("POST /tools/azure-pr-update", h.handleUpdate)
	mux.HandleFunc("POST /tools/azure-pr-merge", h.handleMerge)
	mux.HandleFunc("POST /tools/azure-pr-abandon", h.handleAbandon)
	mux.HandleFunc("POST /tools/azure-pr-approve", h.handleApprove)
}

// ── request / response types ─────────────────────────────────────────────────

type wsContext struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
}

type prCreateReq struct {
	wsContext
	ProjectID    string   `json:"project_id"`
	RepositoryID string   `json:"repository_id"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	SourceBranch string   `json:"source_branch"`
	TargetBranch string   `json:"target_branch"`
	IsDraft      bool     `json:"is_draft"`
	ReviewerIDs  []string `json:"reviewer_ids"`
}

type prCreateResp struct {
	domain.PullRequest
	WorkspaceID       string          `json:"workspace_id,omitempty"`
	WorkspaceResolved bool            `json:"workspace_resolved"`
	WorkspaceMismatch bool            `json:"workspace_mismatch,omitempty"`
	Warnings          []guardWarning  `json:"warnings,omitempty"`
}

type guardWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type disambiguationResp struct {
	DisambiguationRequired bool             `json:"disambiguation_required"`
	Invariant              string           `json:"invariant"`
	Message                string           `json:"message"`
	Candidates             []candidateJSON  `json:"candidates,omitempty"`
}

type candidateJSON struct {
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	Directory   string   `json:"directory"`
	Score       float32  `json:"score"`
	Signals     []string `json:"signals"`
}

func (h *AzurePRHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req prCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	projectID := req.ProjectID
	repoID := req.RepositoryID
	var resp prCreateResp
	resp.WorkspaceResolved = false

	if h.guard != nil {
		gr, err := h.guard.Evaluate(r.Context(), wsapp.GuardInput{
			Kind:         wsapp.KindRemoteMutate,
			WorkspaceID:  req.WorkspaceID,
			SessionID:    req.SessionID,
			SourceBranch: req.SourceBranch,
		})
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "guard evaluation error: "+err.Error())
			return
		}
		if !gr.Decision.Allowed {
			if gr.Decision.Invariant == "I1" {
				var candidates []candidateJSON
				for _, c := range gr.Resolution.Candidates {
					candidates = append(candidates, candidateJSON{
						WorkspaceID: c.Workspace.ID.String(),
						Name:        c.Workspace.Name,
						Directory:   c.Workspace.Directory,
						Score:       c.Score,
						Signals:     c.Signals,
					})
				}
				httputil.WriteJSON(w, http.StatusConflict, disambiguationResp{
					DisambiguationRequired: true,
					Invariant:              gr.Decision.Invariant,
					Message:                gr.Decision.Message,
					Candidates:             candidates,
				})
				return
			}
			httputil.WriteError(w, http.StatusBadRequest, gr.Decision.Message)
			return
		}
		if gr.Workspace != nil {
			ws := gr.Workspace
			if ws.Status == "archived" {
				httputil.WriteError(w, http.StatusBadRequest, "workspace archived — git operations rejected")
				return
			}
			if ws.ADOProject == "" && ws.ADORepoID == "" &&
				string(ws.WorkspaceType) == "component" {
				httputil.WriteError(w, http.StatusUnprocessableEntity,
					"ado_org/project/repo_id not configured for workspace "+ws.ID.String())
				return
			}
			if ws.ADOProject != "" {
				projectID = ws.ADOProject
			}
			if ws.ADORepoID != "" {
				repoID = ws.ADORepoID
			}
			resp.WorkspaceID = ws.ID.String()
			resp.WorkspaceResolved = true
			for _, w := range gr.Warnings {
				resp.Warnings = append(resp.Warnings, guardWarning{Code: w.Code, Message: w.Message})
				if w.Code == "I2" {
					resp.WorkspaceMismatch = true
				}
			}
		}
	}

	pr, err := h.svc.Create(r.Context(), domain.CreatePRRequest{
		ProjectID:    projectID,
		RepositoryID: repoID,
		Title:        req.Title,
		Description:  req.Description,
		SourceBranch: req.SourceBranch,
		TargetBranch: req.TargetBranch,
		IsDraft:      req.IsDraft,
		ReviewerIDs:  req.ReviewerIDs,
	})
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	resp.PullRequest = pr
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type prRefReq struct {
	wsContext
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	PRID         int    `json:"pr_id"`
}

func (h *AzurePRHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req prRefReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	pr, err := h.svc.Get(r.Context(), req.ProjectID, req.RepositoryID, req.PRID)
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, pr)
}

type prListReq struct {
	wsContext
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	Status       string `json:"status"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	AuthorID     string `json:"author_id"`
	ReviewerID   string `json:"reviewer_id"`
	Top          int    `json:"top"`
	Skip         int    `json:"skip"`
}

func (h *AzurePRHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req prListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	projectID, repoID := req.ProjectID, req.RepositoryID
	h.injectWSCoords(r, req.wsContext, &projectID, &repoID)
	prs, err := h.svc.List(r.Context(), projectID, repoID, domain.PRFilter{
		Status:       domain.PRStatus(req.Status),
		SourceBranch: req.SourceBranch,
		TargetBranch: req.TargetBranch,
		AuthorID:     req.AuthorID,
		ReviewerID:   req.ReviewerID,
		Top:          req.Top,
		Skip:         req.Skip,
	})
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"pull_requests": prs, "count": len(prs)})
}

type prUpdateReq struct {
	wsContext
	ProjectID    string  `json:"project_id"`
	RepositoryID string  `json:"repository_id"`
	PRID         int     `json:"pr_id"`
	Title        *string `json:"title"`
	Description  *string `json:"description"`
	IsDraft      *bool   `json:"is_draft"`
	Status       string  `json:"status"`
}

func (h *AzurePRHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req prUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	projectID, repoID := req.ProjectID, req.RepositoryID
	if h.guard != nil {
		gr, err := h.guard.Evaluate(r.Context(), wsapp.GuardInput{
			Kind:        wsapp.KindRemoteMutate,
			WorkspaceID: req.WorkspaceID,
			SessionID:   req.SessionID,
		})
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "guard evaluation error: "+err.Error())
			return
		}
		if !gr.Decision.Allowed {
			httputil.WriteError(w, http.StatusForbidden, gr.Decision.Message)
			return
		}
		if gr.Workspace != nil {
			if gr.Workspace.ADOProject != "" {
				projectID = gr.Workspace.ADOProject
			}
			if gr.Workspace.ADORepoID != "" {
				repoID = gr.Workspace.ADORepoID
			}
		}
	}
	pr, err := h.svc.Update(r.Context(), domain.UpdatePRRequest{
		ProjectID:    projectID,
		RepositoryID: repoID,
		PRID:         req.PRID,
		Title:        req.Title,
		Description:  req.Description,
		IsDraft:      req.IsDraft,
		Status:       domain.PRStatus(req.Status),
	})
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "pr_id": pr.ID, "status": string(pr.Status)})
}

type prMergeReq struct {
	wsContext
	ProjectID          string `json:"project_id"`
	RepositoryID       string `json:"repository_id"`
	PRID               int    `json:"pr_id"`
	MergeStrategy      string `json:"merge_strategy"`
	MergeCommitMessage string `json:"merge_commit_message"`
	DeleteSourceBranch bool   `json:"delete_source_branch"`
}

func (h *AzurePRHandlers) handleMerge(w http.ResponseWriter, r *http.Request) {
	var req prMergeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	projectID, repoID := req.ProjectID, req.RepositoryID
	if h.guard != nil {
		gr, err := h.guard.Evaluate(r.Context(), wsapp.GuardInput{
			Kind:        wsapp.KindRemoteMutate,
			WorkspaceID: req.WorkspaceID,
			SessionID:   req.SessionID,
		})
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "guard evaluation error: "+err.Error())
			return
		}
		if !gr.Decision.Allowed {
			httputil.WriteError(w, http.StatusForbidden, gr.Decision.Message)
			return
		}
		if gr.Workspace != nil {
			if gr.Workspace.ADOProject != "" {
				projectID = gr.Workspace.ADOProject
			}
			if gr.Workspace.ADORepoID != "" {
				repoID = gr.Workspace.ADORepoID
			}
		}
	}
	strategy := domain.MergeStrategy(req.MergeStrategy)
	if strategy == "" {
		strategy = domain.MergeStrategySquash
	}
	pr, err := h.svc.Merge(r.Context(), projectID, repoID, req.PRID, domain.MergeOptions{
		Strategy:           strategy,
		CommitMessage:      req.MergeCommitMessage,
		DeleteSourceBranch: req.DeleteSourceBranch,
	})
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "pr_id": pr.ID, "status": string(pr.Status)})
}

func (h *AzurePRHandlers) handleAbandon(w http.ResponseWriter, r *http.Request) {
	var req prRefReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	projectID, repoID := req.ProjectID, req.RepositoryID
	if h.guard != nil {
		gr, err := h.guard.Evaluate(r.Context(), wsapp.GuardInput{
			Kind:        wsapp.KindRemoteMutate,
			WorkspaceID: req.WorkspaceID,
			SessionID:   req.SessionID,
		})
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "guard evaluation error: "+err.Error())
			return
		}
		if !gr.Decision.Allowed {
			httputil.WriteError(w, http.StatusForbidden, gr.Decision.Message)
			return
		}
		if gr.Workspace != nil {
			if gr.Workspace.ADOProject != "" {
				projectID = gr.Workspace.ADOProject
			}
			if gr.Workspace.ADORepoID != "" {
				repoID = gr.Workspace.ADORepoID
			}
		}
	}
	pr, err := h.svc.Abandon(r.Context(), projectID, repoID, req.PRID)
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "pr_id": pr.ID, "status": string(pr.Status)})
}

type prApproveReq struct {
	wsContext
	ProjectID    string `json:"project_id"`
	RepositoryID string `json:"repository_id"`
	PRID         int    `json:"pr_id"`
	ReviewerID   string `json:"reviewer_id"`
	Vote         string `json:"vote"` // approved | approved-with-suggestions | waiting | rejected | reset
}

func (h *AzurePRHandlers) handleApprove(w http.ResponseWriter, r *http.Request) {
	var req prApproveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	projectID, repoID := req.ProjectID, req.RepositoryID
	if h.guard != nil {
		gr, err := h.guard.Evaluate(r.Context(), wsapp.GuardInput{
			Kind:        wsapp.KindRemoteMutate,
			WorkspaceID: req.WorkspaceID,
			SessionID:   req.SessionID,
		})
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "guard evaluation error: "+err.Error())
			return
		}
		if !gr.Decision.Allowed {
			httputil.WriteError(w, http.StatusForbidden, gr.Decision.Message)
			return
		}
		if gr.Workspace != nil {
			if gr.Workspace.ADOProject != "" {
				projectID = gr.Workspace.ADOProject
			}
			if gr.Workspace.ADORepoID != "" {
				repoID = gr.Workspace.ADORepoID
			}
		}
	}
	vote, err := h.svc.Approve(r.Context(), projectID, repoID, req.PRID, req.ReviewerID, req.Vote)
	if err != nil {
		httputil.WriteError(w, adoprErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"ack":         true,
		"pr_id":       req.PRID,
		"reviewer_id": req.ReviewerID,
		"vote":        vote.Label(),
		"vote_int":    int(vote),
	})
}

// injectWSCoords optionally overrides projectID/repoID from workspace ADO coords.
// Silently skips when guard is nil or workspace cannot be resolved.
func (h *AzurePRHandlers) injectWSCoords(r *http.Request, ws wsContext, projectID, repoID *string) {
	if h.guard == nil || (ws.WorkspaceID == "" && ws.SessionID == "") {
		return
	}
	gr, err := h.guard.Evaluate(r.Context(), wsapp.GuardInput{
		Kind:        wsapp.KindLocalMutate,
		WorkspaceID: ws.WorkspaceID,
		SessionID:   ws.SessionID,
	})
	if err != nil || gr.Workspace == nil {
		return
	}
	if gr.Workspace.ADOProject != "" {
		*projectID = gr.Workspace.ADOProject
	}
	if gr.Workspace.ADORepoID != "" {
		*repoID = gr.Workspace.ADORepoID
	}
}

// adoprErr maps adopr domain + application errors to HTTP status codes. It is
// the shared sanitisation chokepoint for azure-pr-* and azure-comment-* handlers.
func adoprErr(err error) int {
	switch {
	case errors.Is(err, domain.ErrSecurityGate):
		return http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, domain.ErrEmptyProjectID),
		errors.Is(err, domain.ErrEmptyRepositoryID),
		errors.Is(err, domain.ErrEmptyTitle),
		errors.Is(err, domain.ErrEmptyBranch),
		errors.Is(err, domain.ErrInvalidPRID),
		errors.Is(err, domain.ErrInvalidStatus),
		errors.Is(err, apppr.ErrNoUpdateFields),
		errors.Is(err, apppr.ErrEmptyContent),
		errors.Is(err, apppr.ErrInvalidThreadID),
		errors.Is(err, apppr.ErrInvalidCommentID),
		errors.Is(err, apppr.ErrInvalidCommentStatus),
		errors.Is(err, apppr.ErrInvalidMergeStrategy),
		errors.Is(err, apppr.ErrEmptyReviewerID),
		errors.Is(err, apppr.ErrInvalidVoteLabel):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrADORequest):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}
