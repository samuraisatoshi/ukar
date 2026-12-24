// Package skillforgehttp dispatches POST /tools/skillforge.candidate-* MCP
// tool requests (skillforge_candidate-list/-get/-promote/-reject) to the
// skillforgeapp.PromotionService use case. All promotion/rejection LOGIC
// (human-confirmation gate, Store re-read, slug-collision check) lives in the
// app service, per CD-SKILLFORGE-PROMOTION-MCP — this layer only decodes
// JSON, invokes the service, and maps errors to status codes.
package skillforgehttp

import (
	"context"
	"errors"
	"net/http"

	skillforgeapp "github.com/samuraisatoshi/ukar/internal/app/skillforge"
	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// SkillforgeSvc is the skillforge use-case surface used by the HTTP layer.
// The concrete *skillforgeapp.PromotionService satisfies it structurally.
type SkillforgeSvc interface {
	List(ctx context.Context, status skillforge.CandidateStatus) ([]skillforge.SkillCandidate, error)
	Get(ctx context.Context, id string) (skillforge.SkillCandidate, error)
	Promote(ctx context.Context, candidateID string, byHuman bool) (skillforge.SkillCandidate, error)
	Reject(ctx context.Context, candidateID string) (skillforge.SkillCandidate, error)
}

// SkillforgeDeps bundles the dependencies SkillforgeHandlers needs.
type SkillforgeDeps struct {
	Svc SkillforgeSvc
}

// SkillforgeHandlers dispatches POST /tools/skillforge.candidate-* requests.
type SkillforgeHandlers struct {
	deps SkillforgeDeps
}

// NewSkillforgeHandlers constructs SkillforgeHandlers from its dependencies.
func NewSkillforgeHandlers(deps SkillforgeDeps) *SkillforgeHandlers {
	return &SkillforgeHandlers{deps: deps}
}

// Register attaches every skillforge candidate tool endpoint to mux.
func (h *SkillforgeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/skillforge.candidate-list", h.handleList)
	mux.HandleFunc("POST /tools/skillforge.candidate-get", h.handleGet)
	mux.HandleFunc("POST /tools/skillforge.candidate-promote", h.handlePromote)
	mux.HandleFunc("POST /tools/skillforge.candidate-reject", h.handleReject)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// skillforgeErr maps skillforge domain/app sentinels to HTTP status codes.
// Every promotion guardrail violation (missing by_human, not-ready, slug
// collision) is 422 — a well-formed request the current state cannot satisfy;
// not-found is 404; unknown errors are 500.
func skillforgeErr(err error) int {
	switch {
	case errors.Is(err, skillforge.ErrCandidateNotFound):
		return http.StatusNotFound
	case errors.Is(err, skillforge.ErrCandidateNotReady),
		errors.Is(err, skillforge.ErrInvalidTransition),
		errors.Is(err, skillforgeapp.ErrPromotionRequiresHumanConfirmation),
		errors.Is(err, skillforgeapp.ErrCommandAlreadyExists):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Request types
// ---------------------------------------------------------------------------

type candidateListReq struct {
	Status string `json:"status"`
}

type candidateIDReq struct {
	CandidateID string `json:"candidate_id"`
}

type candidatePromoteReq struct {
	CandidateID string `json:"candidate_id"`
	ByHuman     bool   `json:"by_human"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *SkillforgeHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req candidateListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	candidates, err := h.deps.Svc.List(r.Context(), skillforge.CandidateStatus(req.Status))
	if err != nil {
		httputil.WriteError(w, skillforgeErr(err), err.Error())
		return
	}
	if candidates == nil {
		candidates = []skillforge.SkillCandidate{}
	}
	httputil.WriteJSON(w, http.StatusOK, candidates)
}

func (h *SkillforgeHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req candidateIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CandidateID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "candidate_id is required")
		return
	}
	candidate, err := h.deps.Svc.Get(r.Context(), req.CandidateID)
	if err != nil {
		httputil.WriteError(w, skillforgeErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, candidate)
}

// handlePromote forwards by_human verbatim to PromotionService.Promote — the
// HTTP layer applies NO default and NO inference of its own; a missing key
// decodes to Go's zero value (false), which Promote always rejects.
func (h *SkillforgeHandlers) handlePromote(w http.ResponseWriter, r *http.Request) {
	var req candidatePromoteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CandidateID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "candidate_id is required")
		return
	}
	candidate, err := h.deps.Svc.Promote(r.Context(), req.CandidateID, req.ByHuman)
	if err != nil {
		httputil.WriteError(w, skillforgeErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, candidate)
}

func (h *SkillforgeHandlers) handleReject(w http.ResponseWriter, r *http.Request) {
	var req candidateIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CandidateID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "candidate_id is required")
		return
	}
	candidate, err := h.deps.Svc.Reject(r.Context(), req.CandidateID)
	if err != nil {
		httputil.WriteError(w, skillforgeErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, candidate)
}
