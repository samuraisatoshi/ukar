package agentshttp

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"os"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// AgentInstancesHandlers exposes cross-session observability + control over
// spawned domain-agent processes (CD-A2A-PROCESS-SUPERVISOR): any session can
// list what is active/stale and kill one, not only the session that spawned
// it — the supervisor lives in the single shared ukar-core process.
//
// handleList is unauthenticated (read-only observability, same posture as
// agent.roster). handleKill is destructive and requires the same
// registration_token as agent.health (SEC-019 pattern) — fail-closed at 503
// when UKAR_AGENT_TOKEN is not configured, exactly like agent.health.
type AgentInstancesHandlers struct {
	supervisor appregistry.AgentProcessSupervisor

	expectedTokenHash [32]byte
	tokenConfigured   bool
}

// NewAgentInstancesHandlers constructs AgentInstancesHandlers.
func NewAgentInstancesHandlers(supervisor appregistry.AgentProcessSupervisor) *AgentInstancesHandlers {
	h := &AgentInstancesHandlers{supervisor: supervisor}
	if raw := os.Getenv("UKAR_AGENT_TOKEN"); raw != "" {
		h.expectedTokenHash = sha256.Sum256([]byte(raw))
		h.tokenConfigured = true
	}
	return h
}

// Register attaches the two endpoints to mux.
func (h *AgentInstancesHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/agent.instances-list", h.handleList)
	mux.HandleFunc("POST /tools/agent.instances-kill", h.handleKill)
}

type agentInstanceView struct {
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
	CWD        string `json:"cwd"`
	State      string `json:"state"`
	Status     string `json:"status,omitempty"`
	StartedAt  string `json:"started_at"`
}

func (h *AgentInstancesHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	managed, err := h.supervisor.ListManaged(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]agentInstanceView, 0, len(managed))
	for _, m := range managed {
		views = append(views, agentInstanceView{
			InstanceID: string(m.InstanceID),
			Name:       m.Name,
			CWD:        m.CWD,
			State:      m.State,
			Status:     m.Status,
			StartedAt:  m.StartedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"instances": views, "count": len(views)})
}

type agentInstanceKillReq struct {
	InstanceID        string `json:"instance_id"`
	RegistrationToken string `json:"registration_token"`
}

func (h *AgentInstancesHandlers) handleKill(w http.ResponseWriter, r *http.Request) {
	var req agentInstanceKillReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.InstanceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "instance_id is required")
		return
	}

	// SEC-019 pattern (mirrors agent.health): fail-closed when no token was
	// configured at boot; constant-time comparison against the hash computed
	// at construction. This is a destructive, cross-session primitive — it
	// must not be reachable by any local caller with no shared secret.
	if !h.tokenConfigured {
		httputil.WriteError(w, http.StatusServiceUnavailable, "agent auth not configured")
		return
	}
	actual := sha256.Sum256([]byte(req.RegistrationToken))
	if subtle.ConstantTimeCompare(h.expectedTokenHash[:], actual[:]) != 1 {
		httputil.WriteError(w, http.StatusUnauthorized, "invalid registration token")
		return
	}

	if err := h.supervisor.Terminate(r.Context(), domain.InstanceID(req.InstanceID)); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}
