// Package runbookforgehttp dispatches POST /tools/runbookforge.candidate-* MCP
// tool requests (runbookforge_candidate-list/-get/-promote/-reject) to the
// runbookforgeapp.PromotionService use case. All promotion/rejection LOGIC
// (human-confirmation gate, Store re-read, runbook registration) lives in the
// app service — this layer only resolves the workspace, decodes JSON, invokes
// the service, and maps errors to status codes.
package runbookforgehttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	runbookforgeapp "github.com/samuraisatoshi/ukar/internal/app/runbookforge"
	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	"github.com/google/uuid"
)

// RunbookforgeSvc is the use-case surface the HTTP layer needs. The concrete
// *runbookforgeapp.PromotionService satisfies it structurally.
type RunbookforgeSvc interface {
	List(ctx context.Context, workspaceID string, status runbookforge.CandidateStatus) ([]runbookforge.RunbookCandidate, error)
	Get(ctx context.Context, workspaceID, id string) (runbookforge.RunbookCandidate, error)
	Promote(ctx context.Context, workspaceID, candidateID string, byHuman bool) (runbookforge.RunbookCandidate, error)
	Reject(ctx context.Context, workspaceID, candidateID string) (runbookforge.RunbookCandidate, error)
}

// DiscoverSvc is the optional discovery surface. *runbookforgeapp.DiscoveryService
// satisfies it structurally.
type DiscoverSvc interface {
	Discover(ctx context.Context, workspaceID, intendedOp string, k int) ([]runbookforgeapp.RunbookHit, error)
}

// ObserveSvc feeds a raw native-Bash command to the runbookforge detector.
// *runbookforgeapp.CandidateDetectionService satisfies it structurally (Observe).
type ObserveSvc interface {
	Observe(ctx context.Context, workspaceID, occurrenceID, rawCommand string)
}

// WorkspacePathResolver resolves an absolute path (a native Bash execution's cwd)
// to the workspace that owns it; ok=false when the path belongs to no known
// workspace (then the observation is discarded, never mis-attributed). Satisfied
// by an adapter over workspace.WorkspaceResolver.
type WorkspacePathResolver interface {
	ResolveWorkspaceID(ctx context.Context, absPath string) (string, bool)
}

// RunbookforgeHandlers dispatches POST /tools/runbookforge.candidate-* requests
// (and runbookforge.discover when a discovery service is wired).
type RunbookforgeHandlers struct {
	svc             RunbookforgeSvc
	discover        DiscoverSvc
	observer        ObserveSvc
	resolver        WorkspacePathResolver
	observeSem      chan struct{}
	bootWorkspaceID string
}

// NewRunbookforgeHandlers constructs handlers from the promotion service.
func NewRunbookforgeHandlers(svc RunbookforgeSvc) *RunbookforgeHandlers {
	return &RunbookforgeHandlers{svc: svc}
}

// WithDiscovery wires the optional discovery service, enabling the
// runbookforge.discover endpoint.
func (h *RunbookforgeHandlers) WithDiscovery(svc DiscoverSvc) *RunbookforgeHandlers {
	h.discover = svc
	return h
}

// WithObserver wires the optional native-Bash observe surface (the detector plus
// a cwd→workspace resolver), enabling runbookforge.observe. A bounded semaphore
// caps concurrent detached detections (drop-on-full, best-effort).
func (h *RunbookforgeHandlers) WithObserver(svc ObserveSvc, resolver WorkspacePathResolver) *RunbookforgeHandlers {
	h.observer = svc
	h.resolver = resolver
	h.observeSem = make(chan struct{}, observeConcurrency)
	return h
}

// WithBootWorkspaceID sets the boot-time default workspace used when a request
// carries neither the X-Ukar-Workspace header nor a workspace_id body field.
func (h *RunbookforgeHandlers) WithBootWorkspaceID(id string) *RunbookforgeHandlers {
	h.bootWorkspaceID = id
	return h
}

// Register attaches every runbookforge candidate tool endpoint to mux.
func (h *RunbookforgeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/runbookforge.candidate-list", h.handleList)
	mux.HandleFunc("POST /tools/runbookforge.candidate-get", h.handleGet)
	mux.HandleFunc("POST /tools/runbookforge.candidate-promote", h.handlePromote)
	mux.HandleFunc("POST /tools/runbookforge.candidate-reject", h.handleReject)
	if h.discover != nil {
		mux.HandleFunc("POST /tools/runbookforge.discover", h.handleDiscover)
	}
	if h.observer != nil {
		mux.HandleFunc("POST /tools/runbookforge.observe", h.handleObserve)
	}
}

// effectiveWS resolves the workspace: X-Ukar-Workspace header, then the request
// body's workspace_id, then the boot default.
func (h *RunbookforgeHandlers) effectiveWS(r *http.Request, bodyWS string) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	if bodyWS != "" {
		return bodyWS
	}
	return h.bootWorkspaceID
}

// runbookforgeErr maps domain/app sentinels to HTTP status codes.
func runbookforgeErr(err error) int {
	switch {
	case errors.Is(err, runbookforge.ErrCandidateNotFound):
		return http.StatusNotFound
	case errors.Is(err, runbookforge.ErrCandidateNotReady),
		errors.Is(err, runbookforge.ErrInvalidTransition),
		errors.Is(err, runbookforgeapp.ErrPromotionRequiresHumanConfirmation):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

type candidateListReq struct {
	WorkspaceID string `json:"workspace_id"`
	Status      string `json:"status"`
}

type candidateIDReq struct {
	WorkspaceID string `json:"workspace_id"`
	CandidateID string `json:"candidate_id"`
}

type candidatePromoteReq struct {
	WorkspaceID string `json:"workspace_id"`
	CandidateID string `json:"candidate_id"`
	ByHuman     bool   `json:"by_human"`
}

func (h *RunbookforgeHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req candidateListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	candidates, err := h.svc.List(r.Context(), h.effectiveWS(r, req.WorkspaceID), runbookforge.CandidateStatus(req.Status))
	if err != nil {
		httputil.WriteError(w, runbookforgeErr(err), err.Error())
		return
	}
	if candidates == nil {
		candidates = []runbookforge.RunbookCandidate{}
	}
	httputil.WriteJSON(w, http.StatusOK, candidates)
}

func (h *RunbookforgeHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req candidateIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CandidateID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "candidate_id is required")
		return
	}
	candidate, err := h.svc.Get(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.CandidateID)
	if err != nil {
		httputil.WriteError(w, runbookforgeErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, candidate)
}

// handlePromote forwards by_human verbatim — the HTTP layer applies NO default
// and NO inference; a missing key decodes to false, which Promote always rejects.
func (h *RunbookforgeHandlers) handlePromote(w http.ResponseWriter, r *http.Request) {
	var req candidatePromoteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CandidateID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "candidate_id is required")
		return
	}
	candidate, err := h.svc.Promote(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.CandidateID, req.ByHuman)
	if err != nil {
		httputil.WriteError(w, runbookforgeErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, candidate)
}

func (h *RunbookforgeHandlers) handleReject(w http.ResponseWriter, r *http.Request) {
	var req candidateIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CandidateID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "candidate_id is required")
		return
	}
	candidate, err := h.svc.Reject(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.CandidateID)
	if err != nil {
		httputil.WriteError(w, runbookforgeErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, candidate)
}

type discoverReq struct {
	WorkspaceID string `json:"workspace_id"`
	IntendedOp  string `json:"intended_op"`
	K           int    `json:"k"`
}

// handleDiscover answers "is there already a runbook for this op?" via the
// DiscoveryService (similarity search over promoted runbooks). Registered only
// when a discovery service is wired (see WithDiscovery).
func (h *RunbookforgeHandlers) handleDiscover(w http.ResponseWriter, r *http.Request) {
	var req discoverReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.IntendedOp == "" {
		httputil.WriteError(w, http.StatusBadRequest, "intended_op is required")
		return
	}
	hits, err := h.discover.Discover(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.IntendedOp, req.K)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hits == nil {
		hits = []runbookforgeapp.RunbookHit{}
	}
	httputil.WriteJSON(w, http.StatusOK, hits)
}

const (
	observeConcurrency = 4
	observeTimeout     = 30 * time.Second
)

type observeReq struct {
	Command      string `json:"command"`
	Cwd          string `json:"cwd"`
	OccurrenceID string `json:"occurrence_id"`
}

// handleObserve captures a native-Bash command (fed by the PostToolUse hook) into
// the runbookforge detector. It resolves the execution's cwd to the owning
// workspace and, ONLY on a match, hands the raw command to the detector on a
// bounded detached goroutine — the detector normalizes to a secret-free skeleton
// and applies the eligibility gate (this layer reimplements neither). Always
// returns 202: capturing a native op is best-effort and must never fail or block
// the caller.
func (h *RunbookforgeHandlers) handleObserve(w http.ResponseWriter, r *http.Request) {
	var req observeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Command == "" || req.Cwd == "" {
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": false, "reason": "command and cwd are required"})
		return
	}
	real := req.Cwd
	if resolved, err := filepath.EvalSymlinks(req.Cwd); err == nil {
		real = resolved
	}
	wsID, ok := h.resolver.ResolveWorkspaceID(r.Context(), real)
	if !ok {
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": false, "reason": "cwd not in a known workspace"})
		return
	}
	occ := req.OccurrenceID
	if occ == "" {
		occ = uuid.NewString()
	}
	select {
	case h.observeSem <- struct{}{}:
		go func(ws, occurrenceID, cmd string) {
			defer func() { <-h.observeSem }()
			defer func() {
				if rec := recover(); rec != nil {
					slog.Error("runbookforge observe: detector panicked", "recover", rec)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), observeTimeout)
			defer cancel()
			h.observer.Observe(ctx, ws, occurrenceID, cmd)
		}(wsID, occ, req.Command)
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
	default:
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": false, "reason": "at capacity"})
	}
}
