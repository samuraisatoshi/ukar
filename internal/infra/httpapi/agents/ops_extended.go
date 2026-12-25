package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

const (
	maxConcurrentLaunches = 5
	launchReadyTimeout    = 3 * time.Second
)

// agentOpsAllowedModels is the allowlist for model_override in agent-launch-domain.
var agentOpsAllowedModels = map[string]struct{}{
	"anthropic/claude-sonnet-4-6": {},
	"anthropic/claude-opus-4-8":   {},
	"anthropic/claude-haiku-4-5":  {},
}

// AgentOpsExtHandlers provides agent.health, agent.route, agent.launch-domain.
type AgentOpsExtHandlers struct {
	scheduler  *appregistry.AgentSchedulerService
	cb         *appregistry.CircuitBreakerService
	cache      *appregistry.InMemoryRoutingCache
	clock      domain.Clock
	configPath string

	heartbeatRL *tokenBucket // 1 req / 10s per instance
	routeRL     *tokenBucket // 10 req / min per caller

	activeLaunches atomic.Int32

	// SEC-019: token hash is computed once at construction time.
	// If UKAR_AGENT_TOKEN is empty at boot, tokenConfigured is false and all
	// auth attempts are rejected with 503 (fail-closed).
	expectedTokenHash [32]byte
	tokenConfigured   bool
	// secret retains the raw shared token (CD-A2A-SELF-REGISTRATION) so
	// agent.health can recompute the per-instance derived token
	// (DeriveInstanceToken) on every request. This is a deliberate expansion
	// of the secret's in-memory lifetime beyond expectedTokenHash's one-way
	// digest — required because HMAC verification needs the actual key, not
	// just a hash of it. Only ever used to derive a per-instance check; the
	// direct-secret comparison path (expectedTokenHash) is unchanged.
	secret []byte
}

// NewAgentOpsExtHandlers constructs AgentOpsExtHandlers.
// SEC-019: UKAR_AGENT_TOKEN is read and hashed exactly once here.
// An empty token at boot causes fail-closed behaviour (503 on every auth attempt).
func NewAgentOpsExtHandlers(
	scheduler *appregistry.AgentSchedulerService,
	cb *appregistry.CircuitBreakerService,
	cache *appregistry.InMemoryRoutingCache,
	clock domain.Clock,
	configPath string,
) *AgentOpsExtHandlers {
	raw := os.Getenv("UKAR_AGENT_TOKEN")
	h := &AgentOpsExtHandlers{
		scheduler:       scheduler,
		cb:              cb,
		cache:           cache,
		clock:           clock,
		configPath:      configPath,
		heartbeatRL:     newTokenBucket(1, 10*time.Second),
		routeRL:         newTokenBucket(10, time.Minute),
		tokenConfigured: raw != "",
	}
	if raw != "" {
		h.expectedTokenHash = sha256.Sum256([]byte(raw))
		h.secret = []byte(raw)
	}
	return h
}

// Register attaches the three extended agent endpoints to mux.
func (h *AgentOpsExtHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.health", h.handleHealth)
	mux.HandleFunc("POST /tools/agent.route", h.handleRoute)
	mux.HandleFunc("POST /tools/agent.launch-domain", h.handleLaunchDomain)
}

// ── agent.health ──────────────────────────────────────────────────────────────

type agentHealthReq struct {
	Load              int    `json:"load"`
	RegistrationToken string `json:"registration_token"`
}

// handleHealth (touched live for the user's staleness-watch demo, EP-106 Wave 4).
func (h *AgentOpsExtHandlers) handleHealth(w http.ResponseWriter, r *http.Request) {
	// SEC-018: X-Agent-Instance-ID header required.
	instanceID := r.Header.Get("X-Agent-Instance-ID")
	if instanceID == "" {
		httputil.WriteError(w, http.StatusUnauthorized, "X-Agent-Instance-ID header is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req agentHealthReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	// SEC-020: load must be in [0, 100].
	if req.Load < 0 || req.Load > 100 {
		httputil.WriteError(w, http.StatusBadRequest, "load must be between 0 and 100")
		return
	}

	// SEC-019: fail-closed when no token was configured at boot.
	if !h.tokenConfigured {
		httputil.WriteError(w, http.StatusServiceUnavailable, "agent auth not configured")
		return
	}
	// SEC-019: constant-time comparison against hash computed at construction.
	actual := sha256.Sum256([]byte(req.RegistrationToken))
	directSecretMatch := subtle.ConstantTimeCompare(h.expectedTokenHash[:], actual[:]) == 1

	// CD-A2A-SELF-REGISTRATION: additive path — a token derived for THIS
	// instance_id (HMAC-SHA256(secret, instanceID)) is also accepted,
	// letting a spawned process authenticate without ever holding the raw
	// shared secret. Does not weaken the direct-secret path above: it is
	// still checked first and unchanged. DeriveInstanceToken itself refuses
	// an empty secret (ErrEmptySecret) — an error here means instanceTokenMatch
	// stays false, never an implicit pass.
	var instanceTokenMatch bool
	if expectedInstanceToken, derr := appregistry.DeriveInstanceToken(h.secret, instanceID); derr == nil {
		instanceTokenMatch = subtle.ConstantTimeCompare([]byte(expectedInstanceToken), []byte(req.RegistrationToken)) == 1
	}

	if !directSecretMatch && !instanceTokenMatch {
		httputil.WriteError(w, http.StatusUnauthorized, "invalid registration token")
		return
	}

	// Rate limit: 1 request per 10 seconds per instance.
	if !h.heartbeatRL.Allow(instanceID, h.clock.Now()) {
		httputil.WriteError(w, http.StatusTooManyRequests, "heartbeat rate limit exceeded (1 req/10s)")
		return
	}

	inst, err := h.scheduler.RecordHeartbeat(r.Context(), domain.InstanceID(instanceID), req.Load)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "instance not found")
		return
	}
	_ = inst
	w.WriteHeader(http.StatusNoContent)
}

// ── agent.route ───────────────────────────────────────────────────────────────

type agentRouteReq struct {
	Capability string `json:"capability"`
	WorkItemID string `json:"work_item_id"`
}

type agentRouteResp struct {
	RoutingToken string `json:"routing_token"` // opaque UUID — never instance_id
	AgentName    string `json:"agent_name"`
}

func (h *AgentOpsExtHandlers) handleRoute(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req agentRouteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Capability == "" {
		httputil.WriteError(w, http.StatusBadRequest, "capability is required")
		return
	}

	// Rate limit: 10 req/min per caller (use remote addr as key).
	callerKey := r.RemoteAddr
	if !h.routeRL.Allow(callerKey, h.clock.Now()) {
		httputil.WriteError(w, http.StatusTooManyRequests, "route rate limit exceeded (10 req/min)")
		return
	}

	inst, err := h.scheduler.SpawnForCapability(r.Context(), req.Capability)
	if err != nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "no healthy agent available")
		return
	}

	token := appregistry.RoutingToken{
		ID:         domain.HandoffID(generateUUID()),
		InstanceID: inst.ID,
		ProfileID:  inst.ProfileID,
		ExpiresAt:  h.clock.Now().Add(60 * time.Second),
	}
	h.cache.Store(token)

	// SEC-014: return routing_token, never instance_id.
	httputil.WriteJSON(w, http.StatusOK, agentRouteResp{
		RoutingToken: string(token.ID),
		AgentName:    string(inst.ProfileID),
	})
}

// ── agent.launch-domain ───────────────────────────────────────────────────────

type agentLaunchReq struct {
	AgentName     string `json:"agent_name"`
	ModelOverride string `json:"model_override"`
}

func (h *AgentOpsExtHandlers) handleLaunchDomain(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req agentLaunchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.AgentName == "" {
		httputil.WriteError(w, http.StatusBadRequest, "agent_name is required")
		return
	}

	// Validate model_override against allowlist.
	if req.ModelOverride != "" {
		if _, ok := agentOpsAllowedModels[req.ModelOverride]; !ok {
			httputil.WriteError(w, http.StatusBadRequest, "model_override not in allowlist")
			return
		}
	}

	// Validate agent in config + port range.
	result := validateAgentConfig(h.configPath)
	portValid := false
	for _, e := range result.Errors {
		_ = e // errors mean invalid config — reject
	}
	if !result.Valid && len(result.Errors) > 0 {
		// Check if it's specifically a port error for this agent.
		httputil.WriteError(w, http.StatusBadRequest, "agent config invalid: "+result.Errors[0].Message)
		return
	}
	_ = portValid

	// Concurrent launch limit — SEC-031.
	current := h.activeLaunches.Add(1)
	defer h.activeLaunches.Add(-1)
	if current > maxConcurrentLaunches {
		httputil.WriteError(w, http.StatusTooManyRequests, "max concurrent launches reached")
		return
	}

	instanceID := generateUUID()

	// Deprecated stub (ADR-016): keep response backwards-compatible with explicit warning.
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"ack":                true,
		"instance_id":        instanceID,
		"deprecated":         true,
		"deprecation_notice": "agent.launch-domain is deprecated (ADR-016). Use swarm.start (runtime=\"native\") or agent.spawn (mode=\"native\").",
	})
}
