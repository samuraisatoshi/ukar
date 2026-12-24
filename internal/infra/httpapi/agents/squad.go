package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"sync"

	"github.com/google/uuid"
)

// SquadHandlers provides in-memory squad registry: create, route, status.
type SquadHandlers struct {
	mu     sync.RWMutex
	squads map[string]squadDef
}

// NewSquadHandlers constructs SquadHandlers.
func NewSquadHandlers() *SquadHandlers {
	return &SquadHandlers{squads: make(map[string]squadDef)}
}

// Register attaches squad endpoints to mux.
func (h *SquadHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/squad.create", h.handleCreate)
	mux.HandleFunc("POST /tools/squad.route", h.handleRoute)
	mux.HandleFunc("GET /tools/squad.status", h.handleStatus)
}

// ── domain types ──────────────────────────────────────────────────────────────

type squadMember struct {
	AgentID      string   `json:"agent_id"`
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
}

type squadDef struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Members []squadMember `json:"members"`
}

// ── request / response types ──────────────────────────────────────────────────

type squadCreateReq struct {
	Name    string        `json:"name"`
	Members []squadMember `json:"members"`
}

type squadRouteReq struct {
	SquadID    string `json:"squad_id"`
	Capability string `json:"capability"`
}

type squadRouteResp struct {
	SquadID    string `json:"squad_id"`
	AgentID    string `json:"agent_id"`
	Capability string `json:"capability"`
}

// ── handlers ─────────────────────────────────────────────────────────────────

func (h *SquadHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var req squadCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "name is required")
		return
	}
	if len(req.Members) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "members must not be empty")
		return
	}
	for i, m := range req.Members {
		if m.AgentID == "" {
			httputil.WriteError(w, http.StatusBadRequest, "members["+itoa(i)+"].agent_id is required")
			return
		}
	}

	squad := squadDef{
		ID:      uuid.New().String(),
		Name:    req.Name,
		Members: req.Members,
	}

	h.mu.Lock()
	h.squads[squad.ID] = squad
	h.mu.Unlock()

	httputil.WriteJSON(w, http.StatusCreated, map[string]string{"id": squad.ID, "status": "created"})
}

func (h *SquadHandlers) handleRoute(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req squadRouteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SquadID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "squad_id is required")
		return
	}
	if req.Capability == "" {
		httputil.WriteError(w, http.StatusBadRequest, "capability is required")
		return
	}

	h.mu.RLock()
	squad, ok := h.squads[req.SquadID]
	h.mu.RUnlock()

	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "squad not found: "+req.SquadID)
		return
	}

	for _, m := range squad.Members {
		for _, c := range m.Capabilities {
			if c == req.Capability {
				httputil.WriteJSON(w, http.StatusOK, squadRouteResp{
					SquadID:    req.SquadID,
					AgentID:    m.AgentID,
					Capability: req.Capability,
				})
				return
			}
		}
	}

	httputil.WriteError(w, http.StatusNotFound, "no squad member has capability: "+req.Capability)
}

func (h *SquadHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	squadID := r.URL.Query().Get("squad_id")

	h.mu.RLock()
	defer h.mu.RUnlock()

	if squadID != "" {
		sq, ok := h.squads[squadID]
		if !ok {
			httputil.WriteError(w, http.StatusNotFound, "squad not found: "+squadID)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, sq)
		return
	}

	type squadStub struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	stubs := make([]squadStub, 0, len(h.squads))
	for _, sq := range h.squads {
		stubs = append(stubs, squadStub{ID: sq.ID, Name: sq.Name})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
}

// itoa converts an int to string without importing strconv at the package level.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 10)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	if neg {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}
