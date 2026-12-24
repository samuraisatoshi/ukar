package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/agentops"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

// AgentopsSvc is the smalltalk domain surface consumed by HTTP handlers.
type AgentopsSvc interface {
	Toggle(enable bool) agentops.SmalltalkState
	SetLevel(level agentops.SmalltalkLevel) agentops.SmalltalkState
	Stats() agentops.SmalltalkState
}

// AgentopsHandlers dispatches POST /tools/agent.* requests.
type AgentopsHandlers struct {
	svc      AgentopsSvc
	thinkSvc *agentops.MultiRoundThinkService
}

// NewAgentopsHandlers constructs AgentopsHandlers.
// Multi-round reasoning for agent.think uses OLLAMA_URL when set, else the
// claude CLI (headless) when available on PATH, else the silent noop below
// (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
func NewAgentopsHandlers(svc AgentopsSvc) *AgentopsHandlers {
	completer := infrainference.SelectCompleterOr(&agentopsNoop{})
	return &AgentopsHandlers{svc: svc, thinkSvc: agentops.NewMultiRoundThinkService(completer)}
}

// agentopsNoop is a no-op completer when Ollama is absent.
type agentopsNoop struct{}

func (n *agentopsNoop) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return "", nil
}

// Register attaches every agentops endpoint to mux.
func (h *AgentopsHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.think", h.handleThink)
	mux.HandleFunc("POST /tools/agent.smalltalk-toggle", h.handleSmalltalkToggle)
	mux.HandleFunc("POST /tools/agent.smalltalk-stats", h.handleSmalltalkStats)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type agentThinkReq struct {
	Prompt      string `json:"prompt"`
	Rounds      int    `json:"rounds"`
	OllamaModel string `json:"ollama_model"`
}

type agentSmalltalkToggleReq struct {
	Enable bool   `json:"enable"`
	Level  string `json:"level"` // "off"|"lite"|"full"|"ultra"; takes precedence over enable
}

// ── Handlers ──────────────────────────────────────────────────────────

func (h *AgentopsHandlers) handleThink(w http.ResponseWriter, r *http.Request) {
	var req agentThinkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Prompt == "" {
		httputil.WriteError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if req.Rounds > 0 {
		result, err := h.thinkSvc.Think(r.Context(), req.Prompt, req.OllamaModel, req.Rounds)
		if err != nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "ollama unavailable: "+err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, result)
		return
	}
	result, err := agentops.ThinkAboutIt(req.Prompt)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *AgentopsHandlers) handleSmalltalkToggle(w http.ResponseWriter, r *http.Request) {
	var req agentSmalltalkToggleReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	var state agentops.SmalltalkState
	if req.Level != "" {
		state = h.svc.SetLevel(agentops.SmalltalkLevel(req.Level))
	} else {
		state = h.svc.Toggle(req.Enable)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "status": string(state.Level)})
}

func (h *AgentopsHandlers) handleSmalltalkStats(w http.ResponseWriter, r *http.Request) {
	state := h.svc.Stats()
	httputil.WriteJSON(w, http.StatusOK, state)
}
