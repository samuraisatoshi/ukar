package kbhttp

import (
	"errors"
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/sidetask"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// SideTaskHandler serves the 4 sidetask MCP tool endpoints (ukar-kanban profile).
type SideTaskHandler struct{ repo sidetask.Repo }

// NewSideTaskHandler constructs a SideTaskHandler backed by repo.
func NewSideTaskHandler(repo sidetask.Repo) *SideTaskHandler {
	return &SideTaskHandler{repo: repo}
}

// effectiveWS returns the workspace ID from the X-Ukar-Workspace header.
func (h *SideTaskHandler) effectiveWS(r *http.Request) string {
	return r.Header.Get("X-Ukar-Workspace")
}

// Register attaches every sidetask endpoint to mux.
func (h *SideTaskHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/sidetask-create", h.handleCreate)
	mux.HandleFunc("POST /tools/sidetask-close", h.handleClose)
	mux.HandleFunc("POST /tools/sidetask-list", h.handleList)
	mux.HandleFunc("POST /tools/sidetask-get", h.handleGet)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type sideTaskCreateReq struct {
	Title           string `json:"title"`
	Category        string `json:"category"`
	ParentCard      string `json:"parent_card"`
	EpicID          string `json:"epic_id"`
	SprintID        string `json:"sprint_id"`
	SessionID       string `json:"session_id"`
	Reason          string `json:"reason"`
	Decision        string `json:"decision"`
	Action          string `json:"action"`
	ExpectedOutcome string `json:"expected_outcome"`
}

type sideTaskCloseReq struct {
	ID              string `json:"id"`
	ActualOutcome   string `json:"actual_outcome"`
	FailureAnalysis string `json:"failure_analysis"` // optional; recommended when status=failed
	Status          string `json:"status"`            // done | abandoned | failed
}

type sideTaskListReq struct {
	Status     string `json:"status"`
	Category   string `json:"category"`
	ParentCard string `json:"parent_card"`
	SprintID   string `json:"sprint_id"`
	SessionID  string `json:"session_id"`
}

type sideTaskGetReq struct {
	ID string `json:"id"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *SideTaskHandler) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req sideTaskCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	t := &sidetask.SideTask{
		WorkspaceID:     h.effectiveWS(r),
		Title:           req.Title,
		Category:        sidetask.Category(req.Category),
		ParentCard:      req.ParentCard,
		EpicID:          req.EpicID,
		SprintID:        req.SprintID,
		SessionID:       req.SessionID,
		Reason:          req.Reason,
		Decision:        req.Decision,
		Action:          req.Action,
		ExpectedOutcome: req.ExpectedOutcome,
		Status:          sidetask.StatusOpen,
		CreatedAt:       time.Now().UTC(),
	}
	if req.Category == "" {
		t.Category = sidetask.CategoryOperational
	}

	if err := sidetask.Validate(t); err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, sidetask.ErrProductDeliverable) {
			code = http.StatusUnprocessableEntity
		}
		httputil.WriteError(w, code, err.Error())
		return
	}

	saved, err := h.repo.Save(r.Context(), t)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "sidetask: save failed")
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, saved)
}

func (h *SideTaskHandler) handleClose(w http.ResponseWriter, r *http.Request) {
	var req sideTaskCloseReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	closeStatus := sidetask.Status(req.Status)
	if req.Status == "" {
		closeStatus = sidetask.StatusDone
	}

	if err := sidetask.ValidateClose(req.ActualOutcome, closeStatus); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	err := h.repo.Close(r.Context(), req.ID, h.effectiveWS(r), req.ActualOutcome, req.FailureAnalysis, closeStatus, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, sidetask.ErrNotFound):
			httputil.WriteError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, sidetask.ErrAlreadyResolved):
			httputil.WriteError(w, http.StatusConflict, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, "sidetask: close failed")
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *SideTaskHandler) handleList(w http.ResponseWriter, r *http.Request) {
	var req sideTaskListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	f := sidetask.Filter{
		WorkspaceID: h.effectiveWS(r),
		Status:      sidetask.Status(req.Status),
		Category:    sidetask.Category(req.Category),
		ParentCard:  req.ParentCard,
		SprintID:    req.SprintID,
		SessionID:   req.SessionID,
	}
	tasks, err := h.repo.List(r.Context(), f)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "sidetask: list failed")
		return
	}
	if tasks == nil {
		tasks = []*sidetask.SideTask{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"tasks": tasks,
		"count": len(tasks),
	})
}

func (h *SideTaskHandler) handleGet(w http.ResponseWriter, r *http.Request) {
	var req sideTaskGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}

	t, err := h.repo.Get(r.Context(), req.ID, h.effectiveWS(r))
	if err != nil {
		if errors.Is(err, sidetask.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "sidetask: get failed")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, t)
}
