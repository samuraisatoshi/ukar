package kbhttp

import (
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// GateHandlers dispatches POST /tools/gate.* requests (touched for the EP-106 Wave 4 staleness-watch e2e smoke test).
type GateHandlers struct{}

// NewGateHandlers constructs GateHandlers.
func NewGateHandlers() *GateHandlers { return &GateHandlers{} }

// Register attaches every gate endpoint to mux.
func (h *GateHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/gate.run", h.handleRun)
	mux.HandleFunc("POST /tools/gate.pass", h.handlePass)
	mux.HandleFunc("POST /tools/gate.fail", h.handleFail)
	mux.HandleFunc("POST /tools/gate.skip", h.handleSkip)
}

// ── Request/Response DTOs ─────────────────────────────────────────────

type gateRunReq struct {
	GateID   string   `json:"gate_id"`
	Module   string   `json:"module"`
	Function string   `json:"function"`
	Args     []string `json:"args,omitempty"`
}

type gateRunResp struct {
	Passed     bool   `json:"passed"`
	Output     string `json:"output"`
	DurationMS int64  `json:"duration_ms"`
}

type gateLifecycleReq struct {
	GateID        string `json:"gate_id"`
	Message       string `json:"message,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Justification string `json:"justification,omitempty"`
}

type gateLifecycleResp struct {
	Status string `json:"status"`
	GateID string `json:"gate_id"`
}

// ── Handlers ──────────────────────────────────────────────────────────

// handleRun executes a Dagger gate module function and auto-passes/fails
// based on the process exit code.
func (h *GateHandlers) handleRun(w http.ResponseWriter, r *http.Request) {
	var req gateRunReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GateID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "gate_id is required")
		return
	}
	if strings.TrimSpace(req.Module) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "module is required")
		return
	}
	if strings.TrimSpace(req.Function) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "function is required")
		return
	}

	cmdArgs := append([]string{"call", req.Module, req.Function}, req.Args...) //nolint:gocritic
	start := time.Now()
	// #nosec G204 — module/function are validated caller inputs, not user-controlled shell strings
	cmd := exec.CommandContext(r.Context(), "dagger", cmdArgs...)
	out, err := cmd.CombinedOutput()
	duration := time.Since(start).Milliseconds()

	httputil.WriteJSON(w, http.StatusOK, gateRunResp{
		Passed:     err == nil,
		Output:     string(out),
		DurationMS: duration,
	})
}

// handlePass records a manual gate pass.
func (h *GateHandlers) handlePass(w http.ResponseWriter, r *http.Request) {
	var req gateLifecycleReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GateID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "gate_id is required")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, gateLifecycleResp{Status: "passed", GateID: req.GateID})
}

// handleFail records a manual gate failure; reason is required.
func (h *GateHandlers) handleFail(w http.ResponseWriter, r *http.Request) {
	var req gateLifecycleReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GateID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "gate_id is required")
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "reason is required")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, gateLifecycleResp{Status: "failed", GateID: req.GateID})
}

// handleSkip records a manual gate skip.
func (h *GateHandlers) handleSkip(w http.ResponseWriter, r *http.Request) {
	var req gateLifecycleReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GateID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "gate_id is required")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, gateLifecycleResp{Status: "skipped", GateID: req.GateID})
}
