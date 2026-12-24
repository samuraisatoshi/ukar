package agentshttp

import (
	"encoding/json"
	"net/http"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	"github.com/google/uuid"
)

// maxBroadcastTargets caps a single fan-out to bound the blast radius (EP-120 W6).
const maxBroadcastTargets = 500

type broadcastTuple struct {
	Workspace string `json:"workspace"`
	Alias     string `json:"alias"`
}

// agentBroadcastReq is a multicast send. Exactly one selector mode is required:
// workspace (all identities of one workspace), all_workspaces (global, gated), or
// tuples (an explicit set of workspace/alias). transient sessions are never targeted.
type agentBroadcastReq struct {
	Workspace            string                       `json:"workspace,omitempty"`
	AllWorkspaces        bool                         `json:"all_workspaces,omitempty"`
	Tuples               []broadcastTuple             `json:"tuples,omitempty"`
	IncludeSpawned       bool                         `json:"include_spawned,omitempty"` // workspace/all: include spawned (default: residents only)
	OnlineOnly           bool                         `json:"online_only,omitempty"`
	ConfirmAllWorkspaces bool                         `json:"confirm_all_workspaces,omitempty"` // blast-radius guard for all_workspaces
	Message              string                       `json:"message,omitempty"`
	Envelope             *appregistry.MessageEnvelope `json:"envelope,omitempty"`
	CorrelationID        string                       `json:"correlation_id,omitempty"`
}

type broadcastResult struct {
	Workspace  string `json:"workspace"`
	Alias      string `json:"alias"`
	InstanceID string `json:"instance_id"`
	Kind       string `json:"kind"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
}

type agentBroadcastResp struct {
	BroadcastID   string            `json:"broadcast_id"`
	CorrelationID string            `json:"correlation_id"`
	Count         int               `json:"count"`
	Delivered     int               `json:"delivered"`
	Results       []broadcastResult `json:"results"`
	Truncated     bool              `json:"truncated,omitempty"`
}

// handleBroadcast fans one payload out to every identity matched by the selector,
// delivering to each identity's durable inbox server-side (one call, N inboxes).
func (h *AgentSessionHandlers) handleBroadcast(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, agentSessionBodyLimit)
	var req agentBroadcastReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.roster == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "roster unavailable")
		return
	}

	modes := 0
	if req.Workspace != "" {
		modes++
	}
	if req.AllWorkspaces {
		modes++
	}
	if len(req.Tuples) > 0 {
		modes++
	}
	if modes != 1 {
		httputil.WriteError(w, http.StatusBadRequest, "exactly one selector is required: workspace | all_workspaces | tuples")
		return
	}
	if req.AllWorkspaces && !req.ConfirmAllWorkspaces {
		httputil.WriteError(w, http.StatusUnprocessableEntity,
			"all_workspaces broadcast requires confirm_all_workspaces=true (blast-radius guard)")
		return
	}

	broadcastID := uuid.NewString()
	correlationID := req.CorrelationID
	if correlationID == "" {
		correlationID = broadcastID
	}

	payload, envelopeJSON, ok := h.resolveBroadcastPayload(w, &req, correlationID)
	if !ok {
		return
	}

	targets := h.collectBroadcastTargets(req)
	truncated := false
	if len(targets) > maxBroadcastTargets {
		targets = targets[:maxBroadcastTargets]
		truncated = true
	}

	results := make([]broadcastResult, 0, len(targets))
	delivered := 0
	for _, t := range targets {
		res := broadcastResult{Workspace: t.WorkspaceID, Alias: t.Alias, InstanceID: t.InstanceID, Kind: t.Kind}
		switch {
		case t.InstanceID == "":
			res.Error = "no instance"
		default:
			if err := h.delivery.Deliver(r.Context(), domain.InstanceID(t.InstanceID), payload, envelopeJSON); err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
				delivered++
			}
		}
		results = append(results, res)
	}

	httputil.WriteJSON(w, http.StatusOK, agentBroadcastResp{
		BroadcastID:   broadcastID,
		CorrelationID: correlationID,
		Count:         len(results),
		Delivered:     delivered,
		Results:       results,
		Truncated:     truncated,
	})
}

// resolveBroadcastPayload validates the envelope/message and returns the payload and
// its marshaled envelope. An unsigned envelope with no correlation_id inherits the
// broadcast's correlation id so recipients can dedup/scatter-gather the fan-out; a
// signed envelope is delivered untouched to preserve its HMAC.
func (h *AgentSessionHandlers) resolveBroadcastPayload(w http.ResponseWriter, req *agentBroadcastReq, correlationID string) (string, []byte, bool) {
	if req.Envelope == nil {
		if req.Message == "" {
			httputil.WriteError(w, http.StatusBadRequest, "message or envelope is required")
			return "", nil, false
		}
		return req.Message, nil, true
	}
	env := req.Envelope
	if err := env.Validate(); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return "", nil, false
	}
	if env.Signature != "" {
		if !appregistry.VerifyEnvelopeHMAC(env, h.apiToken) {
			httputil.WriteError(w, http.StatusUnauthorized, "invalid message signature")
			return "", nil, false
		}
		env.Verified = true
	} else {
		if h.hmacRequired {
			httputil.WriteError(w, http.StatusUnauthorized, "message signature required")
			return "", nil, false
		}
		if env.CorrelationID == "" {
			env.CorrelationID = correlationID
		}
	}
	envelopeJSON, _ := json.Marshal(env)
	return env.Payload, envelopeJSON, true
}

// collectBroadcastTargets resolves the selector to deliverable identities, always
// excluding transient sessions and honoring include_spawned / online_only.
func (h *AgentSessionHandlers) collectBroadcastTargets(req agentBroadcastReq) []appregistry.RosterEntry {
	var candidates []appregistry.RosterEntry
	switch {
	case len(req.Tuples) > 0:
		for _, t := range req.Tuples {
			if e, ok := h.roster.LookupIdentity(t.Workspace, t.Alias); ok {
				candidates = append(candidates, e)
			}
		}
	case req.Workspace != "":
		candidates = h.roster.ListByWorkspace(req.Workspace, req.IncludeSpawned)
	case req.AllWorkspaces:
		for _, e := range h.roster.List() {
			if !req.IncludeSpawned && e.Kind != appregistry.KindFixed {
				continue
			}
			candidates = append(candidates, e)
		}
	}

	out := make([]appregistry.RosterEntry, 0, len(candidates))
	for _, e := range candidates {
		if e.Kind == appregistry.KindTransient {
			continue
		}
		if req.OnlineOnly && !e.Online {
			continue
		}
		out = append(out, e)
	}
	return out
}
