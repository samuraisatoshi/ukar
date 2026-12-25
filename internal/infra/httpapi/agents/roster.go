package agentshttp

import (
	"errors"
	"net/http"
	"os"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/peercred"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// AgentRosterHandlers exposes the A2A session roster (EP-061, CD-760): live
// sessions announce/heartbeat their presence and others discover them — replacing
// the UKAR_AGENT_NAME env var with automatic, discoverable session identity.
type AgentRosterHandlers struct {
	roster *appregistry.SessionRoster
	// resolveWS derives the workspace_id from a session's cwd (CD-1131 attribution).
	// nil-safe: when nil, workspace_id comes only from the body / X-Ukar-Workspace header.
	resolveWS func(cwd string) string
	// resolveAlias maps a workspace_id to its canonical resident agent alias (EP-120).
	// nil-safe: when nil (or it returns ""), the workspace_id itself is the alias — a
	// stable identity that collapses restarts.
	resolveAlias func(workspaceID string) string
	// gate authorizes identity claims on announce/iam (EP-123 W2, CD-1273).
	// nil-safe: nil = no gating (identical to enforcement off).
	gate *appregistry.IdentityGate
	// apiKeyBinder binds remote scoped mcp_api_keys to their claimed aliases (ADR-017).
	apiKeyBinder *APIKeyIdentityBinder
}

// WithIdentityGate wires the A2A identity gate (CD-1273). Returns the handler for
// chaining. nil gate or enforcement-off means no behavioral change.
func (h *AgentRosterHandlers) WithIdentityGate(g *appregistry.IdentityGate) *AgentRosterHandlers {
	h.gate = g
	return h
}

// WithAPIKeyBinder enables scoped remote API-key A2A authorization (ADR-017).
func (h *AgentRosterHandlers) WithAPIKeyBinder(b *APIKeyIdentityBinder) *AgentRosterHandlers {
	h.apiKeyBinder = b
	return h
}

// identitySecretHeader carries the caller's identity credential (CD-1273) for the
// bearer gate. Delivered over the authenticated channel (UDS/mTLS).
const identitySecretHeader = "X-Ukar-Identity-Secret"

// trustedChannel reports whether the request arrived over an anchor the gate can
// trust to (re)bind an identity without a secret: the local UDS (peercred UID ==
// this process's owner) or a verified mTLS peer. It is the SAME anchor that
// authorizes credential-bootstrap (credential.go), so announce/iam over it are
// legitimate bootstrap-path claims (EP-123 W5-client-fix, CD-A2A-ANNOUNCE-UDS-TRUST).
func (h *AgentRosterHandlers) trustedChannel(r *http.Request) bool {
	return peercred.AuthorizeBootstrap(r.Context(), os.Getuid())
}

// NewAgentRosterHandlers builds the handler over the in-core session roster.
// resolveWS (may be nil) maps a session cwd to its workspace_id for presence
// attribution; resolveAlias (may be nil) maps that workspace_id to its canonical
// resident alias (EP-120 W3/W4).
func NewAgentRosterHandlers(roster *appregistry.SessionRoster, resolveWS func(cwd string) string, resolveAlias func(workspaceID string) string) *AgentRosterHandlers {
	return &AgentRosterHandlers{roster: roster, resolveWS: resolveWS, resolveAlias: resolveAlias}
}

// Register wires the roster endpoints.
func (h *AgentRosterHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.roster-announce", h.handleAnnounce)
	mux.HandleFunc("GET /tools/agent.roster", h.handleList)
	mux.HandleFunc("POST /tools/agent.iam", h.handleIam)
	mux.HandleFunc("POST /tools/agent.roster-deregister", h.handleDeregister)
}

type rosterAnnounceReq struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id,omitempty"` // attribution; falls back to X-Ukar-Workspace header
	Kind        string `json:"kind,omitempty"`         // fixed | spawned | transient; empty = derived (EP-120)
	Client      string `json:"client,omitempty"`       // "claude-code" | "opencode" | custom
	Cwd         string `json:"cwd,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Model       string `json:"model,omitempty"`
	Alias       string `json:"alias,omitempty"`
}

// handleAnnounce upserts the caller's presence and refreshes its heartbeat:
// POST /tools/agent.roster-announce {session_id, client?, cwd?, branch?, model?, alias?}.
func (h *AgentRosterHandlers) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	var req rosterAnnounceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	workspaceID, wsErr := resolveCheckedWS(r, req.WorkspaceID)
	if wsErr != nil {
		httputil.WriteError(w, http.StatusForbidden, wsErr.Error())
		return
	}
	// Hooks announce via a direct curl (no MCP proxy → no X-Ukar-Workspace header),
	// but they always send cwd — derive the workspace_id from it server-side (CD-1131).
	if workspaceID == "" && req.Cwd != "" && h.resolveWS != nil {
		workspaceID = h.resolveWS(req.Cwd)
	}
	claims, hasAPIKey, keyDenied := apiKeyFromReq(r)
	if keyDenied {
		httputil.WriteError(w, http.StatusForbidden, "api key missing id")
		return
	}
	if hasAPIKey {
		if workspaceID == "" || !claims.AllowsWorkspace(workspaceID) {
			httputil.WriteError(w, http.StatusForbidden, "api key scope denied for workspace")
			return
		}
		if h.apiKeyBinder == nil {
			httputil.WriteError(w, http.StatusForbidden, "api key identity binder unavailable")
			return
		}
		// Block overwriting an existing live session owned by local UDS or another key (BLOCKER-3).
		if existingWS, exists := h.roster.WorkspaceForSession(req.SessionID); exists && !h.apiKeyBinder.OwnsSession(req.SessionID, claims.KeyID) {
			_ = existingWS
			httputil.WriteError(w, http.StatusForbidden, "session already owned by another identity")
			return
		}
		if !h.apiKeyBinder.BindOrVerifySession(r.Context(), req.SessionID, claims.KeyID) {
			httputil.WriteError(w, http.StatusForbidden, "session_id bound to another api key")
			return
		}
	}
	// EP-120: a workspaced session with no explicit alias is the resident (fixed)
	// agent; its alias defaults to the workspace's canonical name (falls back to
	// the workspace_id itself). The default is applied INSIDE Announce, after the
	// merge with the established identity — never clobbering a custom alias set
	// via agent.iam (CD-1270) and naming at most one live resident per workspace
	// (CD-1271). req.Alias is forwarded exactly as received.
	fallbackAlias, notice := "", ""
	if req.Alias == "" && workspaceID != "" {
		if h.resolveAlias != nil {
			fallbackAlias = h.resolveAlias(workspaceID)
		}
		if fallbackAlias == "" {
			fallbackAlias = workspaceID
		}
		// CD-A2A-ANNOUNCE-IMPLICIT-ALIAS: that default is a default, not a claim.
		var denied bool
		if fallbackAlias, notice, denied = h.implicitAlias(r, workspaceID, fallbackAlias, req); denied {
			httputil.WriteError(w, http.StatusForbidden,
				"identity claim rejected: present "+identitySecretHeader+" for this (workspace, alias)")
			return
		}
	}
	// CD-1273 / ADR-017: gate an EXPLICIT alias claim. Remote scoped API keys bind
	// (ws, alias) -> key_id without hijacking local UDS identities or other keys.
	if req.Alias != "" {
		if hasAPIKey && h.apiKeyBinder != nil {
			if !apiKeyCanClaimAlias(r.Context(), h.gate, h.apiKeyBinder, claims, workspaceID, req.Alias, r.Header.Get(identitySecretHeader)) {
				httputil.WriteError(w, http.StatusForbidden, "identity claim rejected: api key does not own this (workspace, alias)")
				return
			}
		} else if h.gate != nil {
			if !h.gate.AuthorizeChannel(r.Context(), workspaceID, req.Alias, r.Header.Get(identitySecretHeader), "announce", h.trustedChannel(r)) {
				httputil.WriteError(w, http.StatusForbidden,
					"identity claim rejected: present "+identitySecretHeader+" for this (workspace, alias)")
				return
			}
		}
	}
	if hasAPIKey && req.Alias == "" && fallbackAlias != "" && h.roster.SessionAlias(req.SessionID) == "" && h.roster.FallbackClaimable(workspaceID, fallbackAlias, req.SessionID) {
		// Pre-check ownership before AnnounceWithFallback mutates the live roster (MEDIUM-NEW-1).
		if !apiKeyCanClaimAlias(r.Context(), h.gate, h.apiKeyBinder, claims, workspaceID, fallbackAlias, r.Header.Get(identitySecretHeader)) {
			httputil.WriteError(w, http.StatusForbidden, "identity claim rejected: api key does not own this (workspace, alias)")
			return
		}
	}
	entry := h.roster.AnnounceWithFallback(appregistry.RosterEntry{
		SessionID:   req.SessionID,
		WorkspaceID: workspaceID,
		Kind:        req.Kind,
		Client:      req.Client,
		Cwd:         req.Cwd,
		Branch:      req.Branch,
		Model:       req.Model,
		Alias:       req.Alias,
	}, fallbackAlias)
	if hasAPIKey && h.apiKeyBinder != nil {
		instAddr := string(appregistry.InstanceIDForSession(req.SessionID))
		if !h.apiKeyBinder.BindOrVerifyInstance(r.Context(), instAddr, claims.KeyID) {
			h.roster.Deregister(req.SessionID)
			httputil.WriteError(w, http.StatusForbidden, "instance_id bound to another api key")
			return
		}
	}
	httputil.WriteJSON(w, http.StatusOK, rosterAnnounceResp{RosterEntry: entry, Notice: notice})
}

// handleList returns the live (non-expired) sessions: GET /tools/agent.roster.
func (h *AgentRosterHandlers) handleList(w http.ResponseWriter, _ *http.Request) {
	list := h.roster.List()
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"sessions": list, "count": len(list)})
}

type agentIamReq struct {
	SessionID string `json:"session_id"`
	Alias     string `json:"alias"`
}

// handleIam sets the caller session's friendly alias: POST /tools/agent.iam
// {session_id, alias}. The session must have announced first (CD-762).
func (h *AgentRosterHandlers) handleIam(w http.ResponseWriter, r *http.Request) {
	var req agentIamReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" || req.Alias == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id and alias are required")
		return
	}
	// CD-1273 / ADR-017: gate session ownership and new-alias claim.
	claims, hasAPIKey, keyDenied := apiKeyFromReq(r)
	if keyDenied {
		httputil.WriteError(w, http.StatusForbidden, "api key missing id")
		return
	}
	if ws, ok := h.roster.WorkspaceForSession(req.SessionID); ok {
		if hasAPIKey {
			if !claims.AllowsWorkspace(ws) || h.apiKeyBinder == nil || !h.apiKeyBinder.OwnsSession(req.SessionID, claims.KeyID) {
				httputil.WriteError(w, http.StatusForbidden, "api key does not own this session")
				return
			}
			if !apiKeyCanClaimAlias(r.Context(), h.gate, h.apiKeyBinder, claims, ws, req.Alias, r.Header.Get(identitySecretHeader)) {
				httputil.WriteError(w, http.StatusForbidden, "identity claim rejected: api key does not own this (workspace, alias)")
				return
			}
		} else if h.gate != nil {
			if !h.gate.AuthorizeChannel(r.Context(), ws, req.Alias, r.Header.Get(identitySecretHeader), "iam", h.trustedChannel(r)) {
				httputil.WriteError(w, http.StatusForbidden,
					"identity claim rejected: present "+identitySecretHeader+" for this (workspace, alias)")
				return
			}
		}
	} else if hasAPIKey {
		httputil.WriteError(w, http.StatusForbidden, "session not owned by api key")
		return
	}
	entry, err := h.roster.SetAlias(req.SessionID, req.Alias)
	if errors.Is(err, appregistry.ErrSessionNotFound) {
		httputil.WriteError(w, http.StatusNotFound, "session not in roster — announce first")
		return
	}
	if errors.Is(err, appregistry.ErrAliasConflict) {
		httputil.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, entry)
}

type rosterDeregisterReq struct {
	SessionID string `json:"session_id"`
}

// handleDeregister removes the caller session from the roster immediately:
// POST /tools/agent.roster-deregister {session_id} (Stop/SessionEnd hook, CD-763).
func (h *AgentRosterHandlers) handleDeregister(w http.ResponseWriter, r *http.Request) {
	var req rosterDeregisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	claims, hasAPIKey, keyDenied := apiKeyFromReq(r)
	if keyDenied {
		httputil.WriteError(w, http.StatusForbidden, "api key missing id")
		return
	}
	if hasAPIKey {
		ws, ok := h.roster.WorkspaceForSession(req.SessionID)
		if !ok || !claims.AllowsWorkspace(ws) || h.apiKeyBinder == nil || !h.apiKeyBinder.OwnsSession(req.SessionID, claims.KeyID) {
			httputil.WriteError(w, http.StatusForbidden, "api key does not own this session")
			return
		}
	}
	h.roster.Deregister(req.SessionID)
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "deregistered", "session_id": req.SessionID})
}
