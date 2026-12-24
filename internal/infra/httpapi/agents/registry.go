package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"errors"
	"net/http"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

const agentBodyLimit = 64 * 1024 // 64 KiB — tighter than the global 8 MiB cap

// AgentRegistryHandlers dispatches the 5 agent-registry MCP tools.
type AgentRegistryHandlers struct {
	svc *appregistry.AgentRegistryService
}

// NewAgentRegistryHandlers constructs AgentRegistryHandlers.
func NewAgentRegistryHandlers(svc *appregistry.AgentRegistryService) *AgentRegistryHandlers {
	return &AgentRegistryHandlers{svc: svc}
}

// Register attaches every agent-registry endpoint to mux.
func (h *AgentRegistryHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.register", h.handleRegister)
	mux.HandleFunc("POST /tools/agent.update", h.handleUpdate)
	mux.HandleFunc("POST /tools/agent.activate", h.handleActivate)
	mux.HandleFunc("POST /tools/agent.deactivate", h.handleDeactivate)
	mux.HandleFunc("GET /tools/agent.list", h.handleList)
	mux.HandleFunc("GET /tools/agent.profile", h.handleProfile)
}

// ── request / response types ─────────────────────────────────────────────────

// agentRegisterReq request keys are camelCase — matching the agent_register MCP
// tool schema (the proxy sends displayName/systemPrompt/modelPrimary/allowedTools).
// CD-715 rule: response casing == request schema casing → the agent family is
// camelCase end-to-end.
type agentRegisterReq struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"displayName"`
	Role         string   `json:"role"`
	SystemPrompt string   `json:"systemPrompt"`
	ModelPrimary string   `json:"modelPrimary"`
	Capabilities []string `json:"capabilities"`
	AllowedTools []string `json:"allowedTools"`
}

type agentUpdateReq struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"displayName"`
	Role         string   `json:"role"`
	SystemPrompt string   `json:"systemPrompt"`
	ModelPrimary string   `json:"modelPrimary"`
	Capabilities []string `json:"capabilities"`
	AllowedTools []string `json:"allowedTools"`
}

type agentActivateReq struct {
	ID string `json:"id"`
}

type agentDeactivateReq struct {
	ID string `json:"id"`
}

// agentProfileView is returned by agent-list — system_prompt is intentionally absent.
// All response keys use camelCase (CD-715), matching the agent_register/update tool
// schema. This resolves the original inconsistency (list emitted snake display_name
// vs profile camel) by standardising the whole family on camelCase.
type agentProfileView struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"displayName"`
	Role         string   `json:"role"`
	ModelPrimary string   `json:"modelPrimary"`
	Capabilities []string `json:"capabilities"`
	AllowedTools []string `json:"allowedTools"`
	Status       string   `json:"status"`
	BuiltIn      bool     `json:"builtIn"`
	UpdatedAt    string   `json:"updatedAt"`
}

// agentProfileFull is returned by agent-profile only — includes system_prompt.
type agentProfileFull struct {
	agentProfileView
	SystemPrompt string `json:"systemPrompt"`
}

// ── handlers ─────────────────────────────────────────────────────────────────

func (h *AgentRegistryHandlers) handleRegister(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
	var req agentRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := validateAgentInput(w, req.ID, req.Role, req.SystemPrompt, req.Capabilities); err {
		return
	}

	p := domain.AgentProfile{
		ID:           domain.AgentProfileID(req.ID),
		DisplayName:  req.DisplayName,
		Role:         domain.AgentRole(req.Role),
		SystemPrompt: req.SystemPrompt,
		ModelPrimary: req.ModelPrimary,
		Capabilities: req.Capabilities,
		AllowedTools: req.AllowedTools,
		Status:       domain.StatusDraft,
	}
	if err := h.svc.RegisterAgent(r.Context(), p); err != nil {
		httputil.WriteError(w, agentErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]string{"id": req.ID, "status": "registered"})
}

func (h *AgentRegistryHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
	var req agentUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := validateAgentInput(w, req.ID, req.Role, req.SystemPrompt, req.Capabilities); err {
		return
	}

	p := domain.AgentProfile{
		ID:           domain.AgentProfileID(req.ID),
		DisplayName:  req.DisplayName,
		Role:         domain.AgentRole(req.Role),
		SystemPrompt: req.SystemPrompt,
		ModelPrimary: req.ModelPrimary,
		Capabilities: req.Capabilities,
		AllowedTools: req.AllowedTools,
	}
	if err := h.svc.UpdateAgent(r.Context(), p); err != nil {
		httputil.WriteError(w, agentErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": "updated"})
}

func (h *AgentRegistryHandlers) handleActivate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
	var req agentActivateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.ActivateAgent(r.Context(), domain.AgentProfileID(req.ID)); err != nil {
		httputil.WriteError(w, agentErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": "active"})
}

func (h *AgentRegistryHandlers) handleDeactivate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
	var req agentDeactivateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.DeactivateAgent(r.Context(), domain.AgentProfileID(req.ID)); err != nil {
		httputil.WriteError(w, agentErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": "inactive"})
}

func (h *AgentRegistryHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var filter appregistry.ListAgentsFilter
	if cap := q.Get("capability"); cap != "" {
		filter.Capability = &cap
	} else if status := q.Get("status"); status != "" {
		s := domain.AgentStatus(status)
		filter.Status = &s
	} else if role := q.Get("role"); role != "" {
		ro := domain.AgentRole(role)
		filter.Role = &ro
	}

	profiles, err := h.svc.ListAgents(r.Context(), filter)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	stubs := make([]map[string]string, 0, len(profiles))
	for _, p := range profiles {
		stubs = append(stubs, map[string]string{"id": string(p.ID), "displayName": p.DisplayName, "status": string(p.Status)})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
}

func (h *AgentRegistryHandlers) handleProfile(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	p, err := h.svc.GetAgentProfile(r.Context(), domain.AgentProfileID(id))
	if err != nil {
		httputil.WriteError(w, agentErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, agentProfileFull{
		agentProfileView: toView(p),
		SystemPrompt:     p.SystemPrompt,
	})
}

// ── helpers ───────────────────────────────────────────────────────────────────

var knownRoles = map[string]struct{}{
	"orchestrator": {}, "specialist": {}, "reviewer": {}, "tester": {},
	"documenter": {}, "security_auditor": {}, "architect": {}, "devops": {},
}

// validateAgentInput returns true when a validation error was written to w.
func validateAgentInput(w http.ResponseWriter, id, role, systemPrompt string, capabilities []string) bool {
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return true
	}
	if err := domain.AgentProfileID(id).Validate(); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return true
	}
	if role != "" {
		if _, ok := knownRoles[role]; !ok {
			httputil.WriteError(w, http.StatusBadRequest, "unknown role: "+role)
			return true
		}
	}
	if len(systemPrompt) > 10_000 {
		httputil.WriteError(w, http.StatusBadRequest, "systemPrompt exceeds 10 000 bytes")
		return true
	}
	if len(capabilities) > 20 {
		httputil.WriteError(w, http.StatusBadRequest, "capabilities must not exceed 20 tags")
		return true
	}
	return false
}

func toView(p domain.AgentProfile) agentProfileView {
	return agentProfileView{
		ID:           string(p.ID),
		DisplayName:  p.DisplayName,
		Role:         string(p.Role),
		ModelPrimary: p.ModelPrimary,
		Capabilities: p.Capabilities,
		AllowedTools: p.AllowedTools,
		Status:       string(p.Status),
		BuiltIn:      p.BuiltIn,
		UpdatedAt:    p.UpdatedAt.Format(time.RFC3339),
	}
}

// agentErr maps app/domain errors to HTTP status codes.
func agentErr(err error) int {
	switch {
	case errors.Is(err, appregistry.ErrProfileAlreadyExists),
		errors.Is(err, domain.ErrConcurrentUpdate):
		return http.StatusConflict
	case errors.Is(err, appregistry.ErrBuiltInProfile):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrProfileNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrAlreadyActive),
		errors.Is(err, domain.ErrAlreadyInactive),
		errors.Is(err, domain.ErrSystemPromptTooLong),
		errors.Is(err, domain.ErrInvalidStatus):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}
