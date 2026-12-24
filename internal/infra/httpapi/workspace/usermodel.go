package wshttp

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	usermodelapp "github.com/samuraisatoshi/ukar/internal/app/usermodel"
	usermodeldomain "github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// UserModelHandlers dispatches workspace.user-model-* endpoints
// (EP-USER-MODEL-PORTABLE). Zero business logic: each handler decodes,
// forwards to usermodelapp.UserModelService, and encodes the result.
type UserModelHandlers struct {
	svc *usermodelapp.UserModelService
}

// NewUserModelHandlers constructs the handler.
func NewUserModelHandlers(svc *usermodelapp.UserModelService) *UserModelHandlers {
	return &UserModelHandlers{svc: svc}
}

// Register attaches the five user-model endpoints to mux.
func (h *UserModelHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.user-model-observe", h.handleObserve)
	mux.HandleFunc("POST /tools/workspace.user-model-list", h.handleList)
	mux.HandleFunc("POST /tools/workspace.user-model-reconcile", h.handleReconcile)
	mux.HandleFunc("POST /tools/workspace.user-model-history", h.handleHistory)
	mux.HandleFunc("POST /tools/workspace.user-model-import-claude-memory", h.handleImportClaudeMemory)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type userModelObserveReq struct {
	WorkspaceID string  `json:"workspace_id"`
	HostID      string  `json:"host_id"`
	Topic       string  `json:"topic"`
	Type        string  `json:"type"`
	Claim       string  `json:"claim"`
	Evidence    string  `json:"evidence"`
	Confidence  float64 `json:"confidence"`
}

type userModelTopicReq struct {
	WorkspaceID string `json:"workspace_id"`
	Topic       string `json:"topic"`
}

type userModelImportReq struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectDir  string `json:"project_dir"`
	ClaudeHome  string `json:"claude_home"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *UserModelHandlers) handleObserve(w http.ResponseWriter, r *http.Request) {
	var req userModelObserveReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.HostID == "" {
		writeError(w, http.StatusBadRequest, "host_id is required")
		return
	}
	obs, err := h.svc.Observe(r.Context(), req.HostID, req.WorkspaceID, req.Topic,
		usermodeldomain.ObservationType(req.Type), req.Claim, req.Evidence, req.Confidence)
	if err != nil {
		writeUserModelError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, obs)
}

func (h *UserModelHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req userModelTopicReq
	if !decodeJSON(w, r, &req) {
		return
	}
	active, err := h.svc.List(r.Context(), req.WorkspaceID, req.Topic)
	if err != nil {
		writeUserModelError(w, err)
		return
	}
	if active == nil {
		active = []usermodeldomain.Observation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"observations": active})
}

func (h *UserModelHandlers) handleReconcile(w http.ResponseWriter, r *http.Request) {
	var req userModelTopicReq
	if !decodeJSON(w, r, &req) {
		return
	}
	winner, err := h.svc.Reconcile(r.Context(), req.WorkspaceID, req.Topic)
	if err != nil {
		writeUserModelError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, winner)
}

func (h *UserModelHandlers) handleHistory(w http.ResponseWriter, r *http.Request) {
	var req userModelTopicReq
	if !decodeJSON(w, r, &req) {
		return
	}
	history, err := h.svc.History(r.Context(), req.WorkspaceID, req.Topic)
	if err != nil {
		writeUserModelError(w, err)
		return
	}
	if history == nil {
		history = []usermodeldomain.Observation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"observations": history})
}

func (h *UserModelHandlers) handleImportClaudeMemory(w http.ResponseWriter, r *http.Request) {
	var req userModelImportReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ProjectDir == "" {
		writeError(w, http.StatusBadRequest, "project_dir is required")
		return
	}
	claudeHome := req.ClaudeHome
	if claudeHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "resolve home dir: "+err.Error())
			return
		}
		claudeHome = filepath.Join(home, ".claude")
	}
	result, err := h.svc.ImportClaudeMemory(r.Context(), req.WorkspaceID, claudeHome, req.ProjectDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeUserModelError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usermodeldomain.ErrTopicRequired),
		errors.Is(err, usermodeldomain.ErrClaimRequired),
		errors.Is(err, usermodeldomain.ErrInvalidObservationType):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, usermodeldomain.ErrNoObservations), errors.Is(err, usermodeldomain.ErrObservationNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
