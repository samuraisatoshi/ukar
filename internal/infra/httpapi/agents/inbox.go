package agentshttp

import (
	"context"
	"net/http"
	"sort"

	"github.com/google/uuid"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// inboxIdentityResolver maps a session_id to its durable fixed identity so the
// drain can additively read the identity-addressed inbox (CD-1278). nil-safe.
type inboxIdentityResolver interface {
	IdentityForSession(sessionID string) (workspaceID, alias string, ok bool)
}

// pendingCounter is an optional inbox capability: a non-destructive count of
// unacked messages for an instance. PgAgentInboxRepo implements it; when the
// wired inbox does not, agent.inbox-status degrades to 501.
type pendingCounter interface {
	CountPending(ctx context.Context, instanceID agentregistry.InstanceID) (int, error)
}

// AgentInboxHandlers exposes the durable A2A inbox drain (CD-753). A recipient
// (or the PreToolUse hook, CD-754) drains its pending messages; the drain marks
// them acked atomically so they are never re-delivered. CD-1278: for a fixed
// resident identity the drain additively includes the durable identity-addressed
// inbox, so a session restart still recovers its backlog.
type AgentInboxHandlers struct {
	inbox        agentregistry.InboxPort
	identity     inboxIdentityResolver // nil = identity-addressed drain disabled
	gate         *appregistry.IdentityGate
	apiKeyBinder *APIKeyIdentityBinder // nil = scoped API-key alias ownership disabled
}

// NewAgentInboxHandlers builds the handler over a durable inbox port.
func NewAgentInboxHandlers(inbox agentregistry.InboxPort) *AgentInboxHandlers {
	return &AgentInboxHandlers{inbox: inbox}
}

// WithIdentityResolver wires the roster so the drain can additively read the
// durable identity inbox for fixed sessions (CD-1278). Returns the handler for
// chaining.
func (h *AgentInboxHandlers) WithIdentityResolver(r inboxIdentityResolver) *AgentInboxHandlers {
	h.identity = r
	return h
}

// WithIdentityGate wires the identity gate for local-UDS alias protection on drain (BLOCKER-2).
func (h *AgentInboxHandlers) WithIdentityGate(g *appregistry.IdentityGate) *AgentInboxHandlers {
	h.gate = g
	return h
}

// WithAPIKeyBinder enables scoped remote API-key checks on inbox drain (ADR-017).
func (h *AgentInboxHandlers) WithAPIKeyBinder(b *APIKeyIdentityBinder) *AgentInboxHandlers {
	h.apiKeyBinder = b
	return h
}

// Register wires the inbox endpoints.
func (h *AgentInboxHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.inbox-drain", h.handleDrain)
	mux.HandleFunc("POST /tools/agent.inbox-status", h.handleStatus)
}

type agentInboxDrainReq struct {
	InstanceID string `json:"instance_id"`
	// AgentID is the stable profile name / session_id; when instance_id is absent
	// the deterministic instanceID is derived from it (same SHA1 as CreateSession),
	// so the CD-754 hook can address by name/session.
	AgentID string `json:"agent_id"`
	// WorkspaceID+Alias address the durable identity inbox directly (CD-1278).
	WorkspaceID string `json:"workspace_id"`
	Alias       string `json:"alias"`
	// Format selects optional "compact" UAP/1 TSV lines in CompactLines (ADR-017).
	Format string `json:"format,omitempty"`
}

type agentInboxDrainResp struct {
	InstanceID   string                       `json:"instance_id"`
	Messages     []agentregistry.InboxMessage `json:"messages,omitempty"`
	Format       string                       `json:"format,omitempty"`
	CompactLines []string                     `json:"compact_lines,omitempty"`
	Count        int                          `json:"count"`
}

func deriveInstance(agentID string) agentregistry.InstanceID {
	return agentregistry.InstanceID(uuid.NewSHA1(uuid.NameSpaceDNS, []byte(agentID)).String())
}

// drainTargets returns the inbox addresses to read for a request: the primary
// (instance_id or agent_id-derived), plus — for a fixed identity — the durable
// identity address (CD-1278). Explicit workspace_id+alias address the identity
// inbox directly. Deduplicated, order-stable.
func (h *AgentInboxHandlers) drainTargets(req agentInboxDrainReq) []agentregistry.InstanceID {
	seen := map[agentregistry.InstanceID]bool{}
	var out []agentregistry.InstanceID
	add := func(id agentregistry.InstanceID) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if req.WorkspaceID != "" && req.Alias != "" {
		add(appregistry.IdentityInboxAddr(req.WorkspaceID, req.Alias))
	}
	if req.InstanceID != "" {
		add(agentregistry.InstanceID(req.InstanceID))
	}
	if req.AgentID != "" {
		add(deriveInstance(req.AgentID))
		// CD-1278: a fixed session also drains its durable identity inbox.
		if h.identity != nil {
			if ws, alias, ok := h.identity.IdentityForSession(req.AgentID); ok {
				add(appregistry.IdentityInboxAddr(ws, alias))
			}
		}
	}
	return out
}

func (h *AgentInboxHandlers) handleDrain(w http.ResponseWriter, r *http.Request) {
	var req agentInboxDrainReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	reqWS, wsErr := resolveCheckedWS(r, req.WorkspaceID)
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
		// Require explicit authorized workspace_id and verify ownership on every target (BLOCKER-2).
		if reqWS == "" || !claims.AllowsWorkspace(reqWS) {
			httputil.WriteError(w, http.StatusForbidden, "api key scope denied for workspace")
			return
		}
		if h.apiKeyBinder == nil {
			httputil.WriteError(w, http.StatusForbidden, "api key identity binder unavailable")
			return
		}
		if req.Alias != "" && !apiKeyCanAccessAlias(r.Context(), h.gate, h.apiKeyBinder, claims, reqWS, req.Alias) {
			httputil.WriteError(w, http.StatusForbidden, "api key does not own this (workspace, alias) inbox")
			return
		}
		if req.InstanceID != "" && !h.apiKeyBinder.OwnsInstance(req.InstanceID, claims.KeyID) {
			httputil.WriteError(w, http.StatusForbidden, "api key does not own this instance_id inbox")
			return
		}
		if req.AgentID != "" {
			if !h.apiKeyBinder.OwnsSession(req.AgentID, claims.KeyID) {
				httputil.WriteError(w, http.StatusForbidden, "api key does not own this agent_id inbox")
				return
			}
			if h.identity != nil {
				if ws, alias, ok := h.identity.IdentityForSession(req.AgentID); ok {
					if !claims.AllowsWorkspace(ws) || !apiKeyCanAccessAlias(r.Context(), h.gate, h.apiKeyBinder, claims, ws, alias) {
						httputil.WriteError(w, http.StatusForbidden, "api key does not own this resolved identity inbox")
						return
					}
				}
			}
		}
	}
	if req.WorkspaceID == "" && reqWS != "" {
		req.WorkspaceID = reqWS
	}
	targets := h.drainTargets(req)
	if len(targets) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "instance_id, agent_id, or workspace_id+alias is required")
		return
	}
	var all []agentregistry.InboxMessage
	for _, t := range targets {
		msgs, err := h.inbox.DrainPending(r.Context(), t)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		all = append(all, msgs...)
	}
	// Merge in seq order across addresses so the reader sees a single stream.
	sort.SliceStable(all, func(i, j int) bool { return all[i].Seq < all[j].Seq })
	resp := agentInboxDrainResp{
		InstanceID: string(targets[0]),
		Count:      len(all),
	}
	if req.Format == "compact" {
		// Omit verbose messages in compact mode so wire output realizes UAP/1 token savings (LOW-4).
		resp.Format = "compact"
		resp.CompactLines = make([]string, 0, len(all))
		for _, m := range all {
			line, err := formatCompactFromMessage(m, reqWS)
			if err != nil {
				httputil.WriteError(w, http.StatusInternalServerError, err.Error())
				return
			}
			resp.CompactLines = append(resp.CompactLines, line)
		}
	} else {
		resp.Messages = all
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type agentInboxStatusReq struct {
	WorkspaceID string `json:"workspace_id"`
	Alias       string `json:"alias"`
	AgentID     string `json:"agent_id"`
	InstanceID  string `json:"instance_id"`
}

type agentInboxStatusResp struct {
	Pending int `json:"pending"`
}

// handleStatus reports the count of unacked messages for an addressable inbox
// (CD-1278 delivery ACK): a sender confirms its message was consumed — pending
// drops to 0 once the recipient drains — without depending on the roster
// listing. Non-destructive.
func (h *AgentInboxHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req agentInboxStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	counter, ok := h.inbox.(pendingCounter)
	if !ok {
		httputil.WriteError(w, http.StatusNotImplemented, "inbox does not support pending counts")
		return
	}
	targets := h.drainTargets(agentInboxDrainReq{
		InstanceID: req.InstanceID, AgentID: req.AgentID,
		WorkspaceID: req.WorkspaceID, Alias: req.Alias,
	})
	if len(targets) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id+alias, agent_id, or instance_id is required")
		return
	}
	total := 0
	for _, t := range targets {
		n, err := counter.CountPending(r.Context(), t)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		total += n
	}
	httputil.WriteJSON(w, http.StatusOK, agentInboxStatusResp{Pending: total})
}
