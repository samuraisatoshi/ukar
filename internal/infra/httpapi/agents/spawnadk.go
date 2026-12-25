package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"errors"
	"net/http"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// AgentSpawnADKHandlers serves agent.spawn-adk and agent.spawn-validate.
type AgentSpawnADKHandlers struct {
	registry  *appregistry.AgentRegistryService
	scheduler *appregistry.AgentSchedulerService
}

// NewAgentSpawnADKHandlers constructs AgentSpawnADKHandlers.
func NewAgentSpawnADKHandlers(
	registry *appregistry.AgentRegistryService,
	scheduler *appregistry.AgentSchedulerService,
) *AgentSpawnADKHandlers {
	return &AgentSpawnADKHandlers{registry: registry, scheduler: scheduler}
}

// Register attaches the ADK spawn endpoints to mux.
func (h *AgentSpawnADKHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.spawn-adk", h.handleSpawnADK)
	mux.HandleFunc("POST /tools/agent.spawn-validate", h.handleSpawnValidate)
}

// ── request / response types ──────────────────────────────────────────────────

type agentSpawnADKReq struct {
	AgentID       string `json:"agent_id"`
	ModelOverride string `json:"model_override"`
}

type agentSpawnValidateResp struct {
	Valid    bool               `json:"valid"`
	AgentID  string             `json:"agent_id"`
	Model    string             `json:"model"`
	Errors   []agentConfigIssue `json:"errors"`
}

// ── handlers ─────────────────────────────────────────────────────────────────

func (h *AgentSpawnADKHandlers) handleSpawnADK(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
	var req agentSpawnADKReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.AgentID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "agent_id is required")
		return
	}

	if req.ModelOverride != "" {
		if _, ok := agentOpsAllowedModels[req.ModelOverride]; !ok {
			httputil.WriteError(w, http.StatusBadRequest, "model_override not in allowlist")
			return
		}
	}

	_, err := h.registry.GetAgentProfile(r.Context(), domain.AgentProfileID(req.AgentID))
	if err != nil {
		if errors.Is(err, domain.ErrProfileNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "agent profile not found: "+req.AgentID)
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	inst, err := h.scheduler.SpawnForCapability(r.Context(), req.AgentID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"ack":                true,
		"instance_id":        string(inst.ID),
		"deprecated":         true,
		"deprecation_notice": "agent.spawn-adk is deprecated (ADR-016). Use agent.spawn (mode=\"native\") or swarm.start.",
	})
}


func (h *AgentSpawnADKHandlers) handleSpawnValidate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
	var req agentSpawnADKReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	var errs []agentConfigIssue

	if req.AgentID == "" {
		errs = append(errs, agentConfigIssue{Path: "agent_id", Message: "agent_id is required"})
	} else if err := domain.AgentProfileID(req.AgentID).Validate(); err != nil {
		errs = append(errs, agentConfigIssue{Path: "agent_id", Value: req.AgentID, Message: err.Error()})
	} else if _, err := h.registry.GetAgentProfile(r.Context(), domain.AgentProfileID(req.AgentID)); err != nil {
		if errors.Is(err, domain.ErrProfileNotFound) {
			errs = append(errs, agentConfigIssue{Path: "agent_id", Value: req.AgentID, Message: "profile not found"})
		} else {
			httputil.WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}

	if req.ModelOverride != "" {
		if _, ok := agentOpsAllowedModels[req.ModelOverride]; !ok {
			errs = append(errs, agentConfigIssue{
				Path:    "model_override",
				Value:   req.ModelOverride,
				Message: "model_override not in allowlist",
			})
		}
	}

	if errs == nil {
		errs = []agentConfigIssue{}
	}

	model := req.ModelOverride
	if model == "" && req.AgentID != "" && len(errs) == 0 {
		if p, err := h.registry.GetAgentProfile(r.Context(), domain.AgentProfileID(req.AgentID)); err == nil {
			model = p.ModelPrimary
		}
	}

	httputil.WriteJSON(w, http.StatusOK, agentSpawnValidateResp{
		Valid:   len(errs) == 0,
		AgentID: req.AgentID,
		Model:   model,
		Errors:  errs,
	})
}
