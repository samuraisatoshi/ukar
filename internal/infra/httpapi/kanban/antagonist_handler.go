package kbhttp

import (
	"context"
	"net/http"
	"strings"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// AntagonistHandlers exposes kbapp.AntagonistService over HTTP so that
// client-side callers (the cardtask_move(to=review) hook, scripts/lib/
// ukar-kanban-gate.js) can challenge an already-produced artefact without
// duplicating the antagonist's prompt, model-pinning, or parsing logic —
// this handler is a thin pass-through, nothing more (CD-ANTAGONIST-GATE-PRODUCTION).
type AntagonistHandlers struct {
	svc      *kbapp.AntagonistService
	ontoGate kbapp.OntologyGatePort
}

// NewAntagonistHandlers wires the antagonist against the same claudecli
// backend selector the service requires: Ollama cannot serve the pinned
// Haiku model, so this never routes through the general-purpose "reasoner"
// used elsewhere in this package (see claudecli.AntagonistInference doc).
func NewAntagonistHandlers() *AntagonistHandlers {
	return &AntagonistHandlers{svc: kbapp.NewAntagonistService(claudecli.AntagonistInference())}
}

// NewAntagonistHandlersWithService wires a pre-built multi-provider AntagonistService
// from the composition root (CD-SWARM-07).
func NewAntagonistHandlersWithService(svc *kbapp.AntagonistService) *AntagonistHandlers {
	return &AntagonistHandlers{svc: svc}
}

// WithOntologyGate attaches active ontology rule enrichment to antagonist challenges (ADR-018).
func (h *AntagonistHandlers) WithOntologyGate(port kbapp.OntologyGatePort) *AntagonistHandlers {
	h.ontoGate = port
	return h
}

// Register attaches the antagonist-challenge endpoint to mux.
func (h *AntagonistHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.antagonist-challenge", h.handleChallenge)
}

type antagonistChallengeReq struct {
	ProblemContext     string   `json:"problem_context"`
	ResolutionPremise  string   `json:"resolution_premise"`
	ProducedResolution string   `json:"produced_resolution"`
	AuthorVendor       string   `json:"author_vendor,omitempty"`
	WorkspaceID        string   `json:"workspace_id,omitempty"`
	Symbols            []string `json:"symbols,omitempty"`
}

func (h *AntagonistHandlers) handleChallenge(w http.ResponseWriter, r *http.Request) {
	var req antagonistChallengeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	// Bound inference below server.go's 60s WriteTimeout so slow local models
	// return a structured fail-closed indeterminate JSON instead of an empty drop.
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	headerWS := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	bodyWS := strings.TrimSpace(req.WorkspaceID)
	if headerWS != "" && bodyWS != "" && !strings.EqualFold(headerWS, bodyWS) {
		httputil.WriteError(w, http.StatusForbidden, "workspace_id does not match X-Ukar-Workspace")
		return
	}
	ws := headerWS
	if ws == "" {
		ws = bodyWS
	}
	baseReq := kbapp.AntagonistRequest{
		ProblemContext:     req.ProblemContext,
		ResolutionPremise:  req.ResolutionPremise,
		ProducedResolution: req.ProducedResolution,
	}
	baseReq = kbapp.EnrichAntagonistRequest(ctx, ws, req.Symbols, baseReq, h.ontoGate)
	verdict := h.svc.ChallengeWithOptions(ctx, baseReq, kbapp.ChallengeOptions{AuthorVendor: req.AuthorVendor})
	httputil.WriteJSON(w, http.StatusOK, verdict)
}
