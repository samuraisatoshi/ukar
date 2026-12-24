package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"regexp"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// agentIDRE mirrors the AgentProfileID validation rule from the domain layer.
var agentIDRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// AgentCardHandlers serves the A2A well-known discovery endpoints.
type AgentCardHandlers struct {
	profiles domain.AgentProfileRepo
	baseURL  string
}

// NewAgentCardHandlers constructs AgentCardHandlers.
func NewAgentCardHandlers(profiles domain.AgentProfileRepo, baseURL string) *AgentCardHandlers {
	return &AgentCardHandlers{profiles: profiles, baseURL: baseURL}
}

// Register attaches the well-known A2A discovery endpoints to mux.
func (h *AgentCardHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/agent.json", h.handleSingle)
	mux.HandleFunc("GET /.well-known/agents.json", h.handleAll)
}

// handleSingle returns the AgentCard for a single active profile.
// Query param: agent_id (required, validated against ^[a-z][a-z0-9-]{0,63}$).
func (h *AgentCardHandlers) handleSingle(w http.ResponseWriter, r *http.Request) {
	agentID := r.URL.Query().Get("agent_id")
	if agentID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "agent_id is required")
		return
	}
	if !agentIDRE.MatchString(agentID) {
		httputil.WriteError(w, http.StatusBadRequest, "agent_id must match ^[a-z][a-z0-9-]{0,63}$")
		return
	}

	p, err := h.profiles.FindByID(r.Context(), domain.AgentProfileID(agentID))
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "agent not found")
		return
	}
	if p.Status != domain.StatusActive {
		httputil.WriteError(w, http.StatusNotFound, "agent not found")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, domain.ProfileToCard(p, h.baseURL))
}

// handleAll returns AgentCards for all active profiles.
func (h *AgentCardHandlers) handleAll(w http.ResponseWriter, r *http.Request) {
	profiles, err := h.profiles.FindByStatus(r.Context(), domain.StatusActive)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list agents")
		return
	}

	cards := make([]domain.AgentCard, 0, len(profiles))
	for _, p := range profiles {
		cards = append(cards, domain.ProfileToCard(p, h.baseURL))
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(cards), "agents": cards})
}
