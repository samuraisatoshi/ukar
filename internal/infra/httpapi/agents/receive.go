package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// agentTopicSubscriber subscribes to an instance's A2A broker topic and returns
// a payload channel that closes when the subscription ends. BrokerDeliveryPort
// satisfies this (it ensures the topic exists first, idempotently).
type agentTopicSubscriber interface {
	Subscribe(instanceID agentregistry.InstanceID) (<-chan string, error)
}

// AgentReceiveHandlers exposes the A2A idle-wake push path (CD-756): an SSE
// stream of messages published to the agent's broker topic. It is a pure WAKE
// SIGNAL — it never drains/acks the durable inbox, so it does not compete with
// the PULL hook (CD-754), which remains the content + ack source of truth. A
// per-session subscriber holds this stream open; a frame arriving while the
// agent is idle is the cue to wake it, after which its next tool use fires the
// PULL hook and drains the real content from the durable inbox (CD-753).
//
// Backlog that accrued before the session is delivered by that same PULL hook on
// first activity, so no drain-on-connect is needed here — draining would ack
// messages the idle agent cannot yet consume, losing them.
type AgentReceiveHandlers struct {
	sub agentTopicSubscriber
}

// NewAgentReceiveHandlers builds the handler over a broker topic subscriber.
func NewAgentReceiveHandlers(sub agentTopicSubscriber) *AgentReceiveHandlers {
	return &AgentReceiveHandlers{sub: sub}
}

// Register wires GET /tools/agent.receive.
func (h *AgentReceiveHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/agent.receive", h.handle)
}

// receiveEvent is the SSE wire frame for one A2A message pushed from the broker.
type receiveEvent struct {
	Payload string `json:"payload"`
	Source  string `json:"source"`
}

// handle streams an agent's A2A messages as Server-Sent Events:
// GET /tools/agent.receive?agent_id=<name>  (or ?instance_id=<uuid>).
//
// instanceID is the deterministic uuid v5 of agent_id (same derivation as
// CreateSession / inbox-drain), so callers address by stable name. Each broker
// frame is written as "data: <json>\n\n" and flushed immediately; the handler
// returns when the client disconnects (request context cancelled) or the
// subscription channel closes. Bearer-token auth is enforced upstream by
// RequireToken.
func (h *AgentReceiveHandlers) handle(w http.ResponseWriter, r *http.Request) {
	instanceID := r.URL.Query().Get("instance_id")
	if instanceID == "" {
		if agentID := r.URL.Query().Get("agent_id"); agentID != "" {
			instanceID = uuid.NewSHA1(uuid.NameSpaceDNS, []byte(agentID)).String()
		}
	}
	if instanceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "instance_id or agent_id is required")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	ch, err := h.sub.Subscribe(agentregistry.InstanceID(instanceID))
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case payload, open := <-ch:
			if !open {
				return
			}
			data, mErr := json.Marshal(receiveEvent{Payload: payload, Source: "broker"})
			if mErr != nil {
				continue
			}
			if _, wErr := w.Write([]byte("data: " + string(data) + "\n\n")); wErr != nil {
				return
			}
			flusher.Flush()
		}
	}
}
