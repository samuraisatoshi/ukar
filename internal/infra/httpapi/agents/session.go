package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// agentIDIsUUID matches the standard 8-4-4-4-12 UUID format used for session_ids.
// Non-UUID agentIDs are aliases — they must be resolved via roster or aliasCache
// (CD-998): falling back to InstanceIDForSession(alias) creates a ghost inbox.
var agentIDIsUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func generateUUID() string { return uuid.New().String() }

const agentSessionBodyLimit = 50 * 1024 // 50 KiB

// AgentSessionHandlers dispatches agent lifecycle MCP tools.
type AgentSessionHandlers struct {
	svc       *appregistry.AgentSchedulerService
	registry  *appregistry.AgentRegistryService
	cb        *appregistry.CircuitBreakerService
	cache     *appregistry.InMemoryRoutingCache
	clock     domain.Clock
	roster    *appregistry.SessionRoster
	delivery  appregistry.AgentDeliveryPort
	apiToken     string
	hmacRequired bool // true when apiToken != "": rejects envelopes without signature (CD-981)
	// gate authorizes the declared sender identity on agent.send (EP-123 W2,
	// CD-1273). nil-safe: nil / enforcement-off = no behavioral change.
	gate *appregistry.IdentityGate
	// apiKeyBinder authorizes remote scoped mcp_api_keys on agent.send (ADR-017).
	apiKeyBinder *APIKeyIdentityBinder
}

// WithIdentityGate wires the A2A identity gate for send (CD-1273). Chainable.
func (h *AgentSessionHandlers) WithIdentityGate(g *appregistry.IdentityGate) *AgentSessionHandlers {
	h.gate = g
	return h
}

// WithAPIKeyBinder enables scoped remote API-key A2A authorization (ADR-017).
func (h *AgentSessionHandlers) WithAPIKeyBinder(b *APIKeyIdentityBinder) *AgentSessionHandlers {
	h.apiKeyBinder = b
	return h
}


// NewAgentSessionHandlers constructs AgentSessionHandlers.
func NewAgentSessionHandlers(
	svc *appregistry.AgentSchedulerService,
	registry *appregistry.AgentRegistryService,
	cb *appregistry.CircuitBreakerService,
	cache *appregistry.InMemoryRoutingCache,
	clock domain.Clock,
	roster *appregistry.SessionRoster,
	delivery appregistry.AgentDeliveryPort,
	apiToken string,
) *AgentSessionHandlers {
	return &AgentSessionHandlers{svc: svc, registry: registry, cb: cb, cache: cache, clock: clock, roster: roster, delivery: delivery, apiToken: apiToken, hmacRequired: apiToken != ""}

}

// Register attaches the agent session endpoints to mux.
func (h *AgentSessionHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.spawn", h.handleSpawn)
	mux.HandleFunc("POST /tools/agent.send", h.handleSend)
	mux.HandleFunc("POST /tools/agent.broadcast", h.handleBroadcast)
	mux.HandleFunc("POST /tools/agent.handoff", h.handleHandoff)
	mux.HandleFunc("GET /tools/agent.status", h.handleStatus)
}

// ── request / response types ──────────────────────────────────────────────────

type agentSpawnReq struct {
	AgentID string `json:"agent_id"`
	Mode    string `json:"mode,omitempty"`
}

type agentSpawnResp struct {
	InstanceID   string   `json:"instance_id,omitempty"`
	Health       string   `json:"health"`
	Mode         string   `json:"mode,omitempty"`
	AgentID      string   `json:"agent_id,omitempty"`
	SystemPrompt string   `json:"system_prompt,omitempty"`
	AllowedTools []string `json:"allowed_tools,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	WorkerBrief  string   `json:"worker_brief,omitempty"`
}

type agentSendReq struct {
	AgentID       string                       `json:"agent_id"`
	RoutingToken  string                       `json:"routing_token"`
	Message       string                       `json:"message,omitempty"`  // backward-compat
	Envelope      *appregistry.MessageEnvelope `json:"envelope,omitempty"`
	Compact       *domain.CompactBody          `json:"compact,omitempty"`       // ADR-017 UAP/1 TSV body
	WorkspaceID   string                       `json:"workspace_id,omitempty"`
	FromAlias     string                       `json:"from_alias,omitempty"`
	SenderSession string                       `json:"sender_session,omitempty"` // CD-901: roster validation
}

type agentSendResp struct {
	Status       string `json:"status"`
	Via          string `json:"via,omitempty"`
	Format       string `json:"format,omitempty"`
	WireLine     string `json:"wire_line,omitempty"`
	Discoverable *bool  `json:"discoverable,omitempty"`
	Warning      string `json:"warning,omitempty"`
}

type agentHandoffReq struct {
	WorkItemID   string `json:"work_item_id"`
	TargetAgent  string `json:"target_agent"`
	Instructions string `json:"instructions"`
}

type agentHandoffResp struct {
	HandoffID  string `json:"handoff_id"`
	InstanceID string `json:"instance_id"`
}

// agentStatusView intentionally omits instance_id and internal topology.
type agentStatusView struct {
	WorkItemID string `json:"work_item_id"`
	Health     string `json:"health"`
	ElapsedSec int64  `json:"elapsed_sec"`
}

// ── handlers ─────────────────────────────────────────────────────────────────

func (h *AgentSessionHandlers) handleSpawn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentSessionBodyLimit)
	var req agentSpawnReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.AgentID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "agent_id is required")
		return
	}

	// Verify profile exists before spawning.
	profile, err := h.registry.GetAgentProfile(r.Context(), domain.AgentProfileID(req.AgentID))
	if err != nil {
		if errors.Is(err, domain.ErrProfileNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "agent profile not found: "+req.AgentID)
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	// ADR-016: default to native brief mode without creating phantom localhost:9000 rows.
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" || mode == "native" {
		httputil.WriteJSON(w, http.StatusOK, agentSpawnResp{
			Health:       "native",
			Mode:         "native",
			AgentID:      string(profile.ID),
			SystemPrompt: profile.SystemPrompt,
			AllowedTools: profile.AllowedTools,
			Capabilities: profile.Capabilities,
			WorkerBrief:  profile.SystemPrompt,
		})
		return
	}
	if mode != "external" {
		httputil.WriteError(w, http.StatusBadRequest, "mode must be \"native\" or \"external\"")
		return
	}

	inst, err := h.svc.SpawnForCapability(r.Context(), req.AgentID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, agentSpawnResp{
		InstanceID: string(inst.ID),
		Health:     string(inst.Status),
		Mode:       "external",
	})
}

func (h *AgentSessionHandlers) handleSend(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentSessionBodyLimit)
	var req agentSendReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	// Resolve authoritative workspace and reject any mismatch across header/body/envelope (LOW-2).
	if req.WorkspaceID != "" && req.Envelope != nil && req.Envelope.SenderWorkspace != "" &&
		!strings.EqualFold(strings.TrimSpace(req.WorkspaceID), strings.TrimSpace(req.Envelope.SenderWorkspace)) {
		httputil.WriteError(w, http.StatusForbidden, "workspace mismatch between workspace_id and envelope sender_workspace")
		return
	}
	bodyWS := req.WorkspaceID
	if bodyWS == "" && req.Envelope != nil {
		bodyWS = req.Envelope.SenderWorkspace
	}
	reqWS, wsErr := resolveCheckedWS(r, bodyWS)
	if wsErr != nil {
		httputil.WriteError(w, http.StatusForbidden, wsErr.Error())
		return
	}
	claims, hasAPIKey, keyDenied := apiKeyFromReq(r)
	if keyDenied {
		httputil.WriteError(w, http.StatusForbidden, "api key missing id")
		return
	}
	if hasAPIKey {
		if reqWS == "" || !claims.AllowsWorkspace(reqWS) {
			httputil.WriteError(w, http.StatusForbidden, "api key scope denied for workspace")
			return
		}
		// Enforce recipient workspace isolation for scoped remote API keys (MEDIUM-2).
		if targetWS, ok := targetWorkspaceFor(h.roster, req.AgentID); ok && !claims.AllowsWorkspace(targetWS) {
			httputil.WriteError(w, http.StatusForbidden, "api key scope denied for recipient workspace")
			return
		}
	}

	// Resolve the payload: envelope takes precedence over compact, then legacy message field.
	var payload string
	var wireFormat, wireLine string
	var envelopeJSON []byte // CD-907: persisted in inbox for structured sends
	if req.Envelope != nil {
		if err := req.Envelope.Validate(); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		payload = req.Envelope.Payload
		// CD-902: verify HMAC when signature is present.
		if req.Envelope.Signature != "" {
			if !appregistry.VerifyEnvelopeHMAC(req.Envelope, h.apiToken) {
				httputil.WriteError(w, http.StatusUnauthorized, "invalid message signature")
				return
			}
			req.Envelope.Verified = true
		} else {
			req.Envelope.Verified = false // backward-compat: sem signature
			if h.hmacRequired {
				httputil.WriteError(w, http.StatusUnauthorized, "message signature required")
				return
			}
		}

		// CD-907: marshal envelope for inbox persistence.
		if j, err := json.Marshal(req.Envelope); err == nil {
			envelopeJSON = j
		}
	} else if req.Compact != nil {
		fromAlias := strings.TrimSpace(req.FromAlias)
		if fromAlias == "" && hasAPIKey {
			fromAlias = claims.KeyID
		}
		if fromAlias == "" {
			fromAlias = strings.TrimSpace(req.SenderSession)
		}
		encoded, marker, err := encodeCompactPayload(reqWS, fromAlias, *req.Compact)
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		payload, wireFormat, wireLine, envelopeJSON = encoded, "compact", encoded, marker
		if req.FromAlias == "" {
			req.FromAlias = fromAlias
		}
	} else {
		if req.Message == "" {
			httputil.WriteError(w, http.StatusBadRequest, "message, compact, or envelope is required")
			return
		}
		payload = req.Message
	}

	// CD-901/904: resolve sender identity — envelope > top-level field > X-Ukar-Session-ID header.
	senderSession := req.SenderSession
	if req.Envelope != nil && req.Envelope.SenderSession != "" {
		senderSession = req.Envelope.SenderSession
	}
	if senderSession == "" {
		senderSession = r.Header.Get("X-Ukar-Session-ID")
	}
	// CD-983: when HMAC is required, roster validation is mandatory.
	if h.hmacRequired {
		if senderSession == "" {
			httputil.WriteError(w, http.StatusBadRequest, "sender_session required when HMAC enforcement is active")
			return
		}
		if h.roster == nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "roster unavailable — cannot verify sender identity")
			return
		}
		if _, ok := h.roster.Resolve(senderSession); !ok {
			httputil.WriteError(w, http.StatusForbidden, "sender not in roster — announce first")
			return
		}
		if hasAPIKey && (h.apiKeyBinder == nil || !h.apiKeyBinder.OwnsSession(senderSession, claims.KeyID)) {
			httputil.WriteError(w, http.StatusForbidden, "api key does not own sender_session")
			return
		}
	}
	// CD-A2A-SESSIONID-REPRO: no sender-resolution gate in non-HMAC (local, trusted)
	// mode. The injected X-Ukar-Session-ID can drift from the id the session actually
	// announced (coreClient by-CC → ppid → legacy fallback chain), so Resolve fails
	// even while the sender is online under another id — producing false 403s
	// ("sender not in roster — announce first"). senderSession feeds only that check;
	// the recipient is resolved independently below (roster → aliasCache → 404/direct).
	// Strict sender verification stays enforced in the HMAC branch above (production).

	// CD-1273 / ADR-017: gate the declared sender identity by scoped API key or credential.
	senderWS, senderAlias := reqWS, strings.TrimSpace(req.FromAlias)
	if req.Envelope != nil {
		if req.Envelope.SenderWorkspace != "" {
			senderWS = req.Envelope.SenderWorkspace
		}
		if req.Envelope.SenderAlias != "" {
			senderAlias = req.Envelope.SenderAlias
		}
	}
	if hasAPIKey {
		if senderAlias != "" {
			if h.apiKeyBinder == nil || !apiKeyCanClaimAlias(r.Context(), h.gate, h.apiKeyBinder, claims, senderWS, senderAlias, r.Header.Get(identitySecretHeader)) {
				httputil.WriteError(w, http.StatusForbidden, "sender identity claim rejected: api key does not own this (workspace, alias)")
				return
			}
		}
	} else if h.gate != nil {
		// Check identity credential for both envelope sends and non-API-key compact sends (MEDIUM-1).
		if req.Compact != nil && senderWS != "" && senderAlias != "" {
			if !h.gate.Authorize(r.Context(), senderWS, senderAlias, r.Header.Get(identitySecretHeader), "send") {
				httputil.WriteError(w, http.StatusForbidden, "sender identity claim rejected: present "+identitySecretHeader)
				return
			}
		} else if req.Envelope != nil && req.Envelope.SenderWorkspace != "" && req.Envelope.SenderAlias != "" {
			if !h.gate.Authorize(r.Context(), req.Envelope.SenderWorkspace, req.Envelope.SenderAlias, r.Header.Get(identitySecretHeader), "send") {
				httputil.WriteError(w, http.StatusForbidden, "sender identity claim rejected: present "+identitySecretHeader)
				return
			}
		}
	}

	var instanceID domain.InstanceID
	// profileID tracks which agent profile the circuit breaker should guard.
	// In the routing-token path req.AgentID is empty; derive from token.ProfileID.
	// In the direct agent_id path it equals req.AgentID. (CD-715 bug fix)
	var profileID domain.AgentProfileID

	// Resolve instance from routing_token or agent_id.
	if req.RoutingToken != "" {
		token, err := h.cache.Consume(domain.HandoffID(req.RoutingToken), h.clock.Now())
		if errors.Is(err, appregistry.ErrRoutingTokenExpired) {
			httputil.WriteError(w, http.StatusUnprocessableEntity, "routing token has expired")
			return
		}
		if errors.Is(err, appregistry.ErrInvalidRoutingToken) {
			httputil.WriteError(w, http.StatusUnprocessableEntity, "routing token not found or already consumed")
			return
		}
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
		instanceID = token.InstanceID
		profileID = token.ProfileID // resolved from token — not req.AgentID (which is "")
	} else if req.AgentID != "" {
		// A2A delivery is by session identity and durable via the broker inbox
		// (EP-061). Resolve a live roster session/alias; otherwise treat agent_id
		// as a session_id and deliver to its deterministic instance directly — the
		// durable inbox (CD-753) holds it even if the recipient is idle or out of
		// the roster (CD-765). No capability spawn: that created a phantom instance
		// with a placeholder endpoint and 500'd on every roster miss.
		profileID = domain.AgentProfileID(req.AgentID)
		if h.cb.IsOpen(profileID) {
			httputil.WriteError(w, http.StatusServiceUnavailable, "agent circuit breaker is open — retry later")
			return
		}
		via := "direct"
		isAlias := !agentIDIsUUID.MatchString(req.AgentID)
		var target domain.InstanceID
		if h.roster != nil {
			if id, ok := h.roster.Resolve(req.AgentID); ok {
				// Live session found in roster — best case.
				target, via = id, "roster"
			} else if isAlias {
				// CD-998: alias not in live roster; try the persistent aliasCache.
				// This avoids ghost inbox delivery (InstanceIDForSession(alias) is wrong
				// for aliases — it must only be applied to real session_ids / UUIDs).
				if id, ok := h.roster.ResolveStale(req.AgentID); ok {
					target, via = id, "alias-cached"
				} else {
					// Never-registered alias — explicit 404 beats silent ghost delivery.
					httputil.WriteError(w, http.StatusNotFound,
						"alias not found in roster — ensure target session is online and has called agent.iam")
					return
				}
			} else {
				// UUID-format agentID: treat as session_id; deterministic inbox address is correct.
				target = appregistry.InstanceIDForSession(req.AgentID)
			}
		} else {
			// No roster — degrade to direct delivery for all IDs (same as pre-CD-998
			// behavior). This branch only fires in tests; production always has a roster.
			target = appregistry.InstanceIDForSession(req.AgentID)
		}
		// CD-1278: for a fixed (resident) identity, deliver to the durable identity
		// inbox address instead of the ephemeral per-session instance, so a recipient
		// restart (new session_id → new instance) still drains this backlog. The
		// drain path (inbox-drain) reads the identity address additively.
		if h.roster != nil {
			if idAddr, okID := h.roster.FixedIdentityInbox(req.AgentID); okID {
				target = idAddr
			}
		}
		if err := h.delivery.Deliver(r.Context(), target, payload, envelopeJSON); err != nil {
			h.cb.RecordFailure(profileID)
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		resp := agentSendResp{Status: "sent", Via: via, Format: wireFormat, WireLine: wireLine}
		if via == "direct" {
			notDiscoverable := false
			resp.Discoverable = &notDiscoverable
			resp.Warning = "target not found in roster — message delivered to inbox via session_id, delivery unconfirmed"
		} else if via == "alias-cached" {
			notDiscoverable := false
			resp.Discoverable = &notDiscoverable
			resp.Warning = "alias resolved via cache — session offline, message queued in last-known inbox"
		}
		httputil.WriteJSON(w, http.StatusOK, resp)
		return
	} else {
		httputil.WriteError(w, http.StatusBadRequest, "agent_id or routing_token is required")
		return
	}

	// Circuit breaker check (agent profile level, not instance level).
	// Uses profileID so both paths guard the real agent, not an empty string.
	if h.cb.IsOpen(profileID) {
		httputil.WriteError(w, http.StatusServiceUnavailable, "agent circuit breaker is open — retry later")
		return
	}

	if err := h.svc.SendMessage(r.Context(), instanceID, payload); err != nil {
		if errors.Is(err, appregistry.ErrCircuitOpen) {
			h.cb.RecordFailure(profileID)
			httputil.WriteError(w, http.StatusServiceUnavailable, "circuit open — agent unavailable")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (h *AgentSessionHandlers) handleHandoff(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentSessionBodyLimit)
	var req agentHandoffReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkItemID == "" || req.TargetAgent == "" {
		httputil.WriteError(w, http.StatusBadRequest, "work_item_id and target_agent are required")
		return
	}

	// Resolve or spawn target instance.
	inst, err := h.svc.SpawnForCapability(r.Context(), req.TargetAgent)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	now := h.clock.Now()
	handoffReq := domain.HandoffRequest{
		ID:               domain.HandoffID(generateUUID()),
		WorkItemID:       req.WorkItemID,
		TargetInstanceID: inst.ID,
		Instructions:     req.Instructions,
		SentAt:           now,
		AckDeadline:      now.Add(2 * time.Minute),
	}

	result, err := h.svc.CreateHandoff(r.Context(), handoffReq)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, agentHandoffResp{
		HandoffID:  string(result.ID),
		InstanceID: string(inst.ID),
	})
}

func (h *AgentSessionHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	workItemID := r.URL.Query().Get("work_item_id")

	if workItemID != "" {
		handoffs, err := h.svc.GetHandoffsByWorkItem(r.Context(), workItemID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
		views := make([]agentStatusView, 0, len(handoffs))
		for _, hf := range handoffs {
			views = append(views, agentStatusView{
				WorkItemID: hf.WorkItemID,
				Health:     string(hf.Status),
				ElapsedSec: int64(h.clock.Now().Sub(hf.SentAt).Seconds()),
			})
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(views), "items": views})

		return
	}

	// No filter — return summary (intentionally no instance_id exposed).
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
