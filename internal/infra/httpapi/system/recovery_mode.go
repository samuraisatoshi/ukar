package syshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"strings"
	"sync"
	"time"
)

const recoveryMaxMinutes = 60

// RecoveryModeHandlers manages a session-scoped governance bypass flag.
// When active, downstream callers may relax gate constraints for incident recovery.
type RecoveryModeHandlers struct {
	mu    sync.Mutex
	state *recoveryModeState
}

type recoveryModeState struct {
	ExpiresAt     time.Time
	Justification string
}

// NewRecoveryModeHandlers constructs RecoveryModeHandlers.
func NewRecoveryModeHandlers() *RecoveryModeHandlers { return &RecoveryModeHandlers{} }

// Register attaches recovery-mode endpoints to mux.
func (h *RecoveryModeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/recovery-mode.activate", h.handleActivate)
	mux.HandleFunc("POST /tools/recovery-mode.deactivate", h.handleDeactivate)
	mux.HandleFunc("GET /tools/recovery-mode.status", h.handleStatus)
}

// ── DTOs ──────────────────────────────────────────────────────────────────────

type recoveryActivateReq struct {
	Justification   string `json:"justification"`
	DurationMinutes int    `json:"duration_minutes,omitempty"`
}

type recoveryActivateResp struct {
	Active        bool   `json:"active"`
	ExpiresAt     string `json:"expires_at"`
	Justification string `json:"justification"`
}

type recoveryStatusResp struct {
	Active        bool   `json:"active"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	Justification string `json:"justification,omitempty"`
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func (h *RecoveryModeHandlers) handleActivate(w http.ResponseWriter, r *http.Request) {
	var req recoveryActivateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Justification) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "justification is required")
		return
	}

	mins := req.DurationMinutes
	if mins <= 0 || mins > recoveryMaxMinutes {
		mins = recoveryMaxMinutes
	}

	expiresAt := time.Now().Add(time.Duration(mins) * time.Minute)

	h.mu.Lock()
	h.state = &recoveryModeState{ExpiresAt: expiresAt, Justification: req.Justification}
	h.mu.Unlock()

	httputil.WriteJSON(w, http.StatusOK, recoveryActivateResp{
		Active:        true,
		ExpiresAt:     expiresAt.UTC().Format(time.RFC3339),
		Justification: req.Justification,
	})
}

func (h *RecoveryModeHandlers) handleDeactivate(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.state = nil
	h.mu.Unlock()
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"active": false})
}

func (h *RecoveryModeHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	s := h.state
	if s != nil && time.Now().After(s.ExpiresAt) {
		h.state = nil
		s = nil
	}
	h.mu.Unlock()

	if s == nil {
		httputil.WriteJSON(w, http.StatusOK, recoveryStatusResp{Active: false})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, recoveryStatusResp{
		Active:        true,
		ExpiresAt:     s.ExpiresAt.UTC().Format(time.RFC3339),
		Justification: s.Justification,
	})
}
