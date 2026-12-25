package agentshttp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// SquadStore persists workspace-scoped squads (Postgres in production; ADR-016).
type SquadStore interface {
	Create(ctx context.Context, sq SquadDef) error
	Get(ctx context.Context, workspaceID, id string) (SquadDef, bool, error)
	List(ctx context.Context, workspaceID string) ([]SquadDef, error)
}

// SquadHandlers provides workspace-scoped squad registry: create, route, status.
// Falls back to an in-memory map when no SquadStore is attached (unit tests).
type SquadHandlers struct {
	mu     sync.RWMutex
	squads map[string]SquadDef
	store  SquadStore
}

// NewSquadHandlers constructs SquadHandlers.
func NewSquadHandlers() *SquadHandlers {
	return &SquadHandlers{squads: make(map[string]SquadDef)}
}

// WithStore attaches a persistent, workspace-scoped SquadStore (e.g. PostgreSQL).
func (h *SquadHandlers) WithStore(s SquadStore) *SquadHandlers {
	h.store = s
	return h
}

// Register attaches squad endpoints to mux.
func (h *SquadHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/squad.create", h.handleCreate)
	mux.HandleFunc("POST /tools/squad.route", h.handleRoute)
	mux.HandleFunc("GET /tools/squad.status", h.handleStatus)
}

// SquadMember describes one member of a workspace-scoped squad.
type SquadMember struct {
	AgentID      string   `json:"agent_id"`
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
}

// SquadDef is the persisted/API representation of a workspace-scoped squad.
type SquadDef struct {
	ID          string        `json:"id"`
	WorkspaceID string        `json:"workspace_id,omitempty"`
	Name        string        `json:"name"`
	Members     []SquadMember `json:"members"`
}

type squadCreateReq struct {
	WorkspaceID string        `json:"workspace_id"`
	Name        string        `json:"name"`
	Members     []SquadMember `json:"members"`
}

type squadRouteReq struct {
	WorkspaceID string `json:"workspace_id"`
	SquadID     string `json:"squad_id"`
	Capability  string `json:"capability"`
}

type squadRouteResp struct {
	SquadID    string `json:"squad_id"`
	AgentID    string `json:"agent_id"`
	Capability string `json:"capability"`
}

// squadWS enforces X-Ukar-Workspace precedence and rejects cross-workspace mismatch (403).
func squadWS(r *http.Request, bodyWS string) (string, error) {
	headerWS := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	trimmedBody := strings.TrimSpace(bodyWS)
	if headerWS != "" && trimmedBody != "" && !strings.EqualFold(headerWS, trimmedBody) {
		return "", fmt.Errorf("cross-workspace mismatch: body workspace_id %q does not match X-Ukar-Workspace %q", trimmedBody, headerWS)
	}
	if headerWS != "" {
		return headerWS, nil
	}
	if trimmedBody != "" {
		return trimmedBody, nil
	}
	return strings.TrimSpace(r.URL.Query().Get("workspace_id")), nil
}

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
	ws, werr := squadWS(r, req.WorkspaceID)
	if werr != nil {
		httputil.WriteError(w, http.StatusForbidden, werr.Error())
		return
	}
	if h.store != nil && ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	squad := SquadDef{
		ID:          uuid.New().String(),
		WorkspaceID: ws,
		Name:        req.Name,
		Members:     req.Members,
	}

	if h.store != nil {
		if err := h.store.Create(r.Context(), squad); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		h.mu.Lock()
		h.squads[squad.ID] = squad
		h.mu.Unlock()
	}

	httputil.WriteJSON(w, http.StatusCreated, map[string]string{"id": squad.ID, "status": "created", "workspace_id": ws})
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
	ws, werr := squadWS(r, req.WorkspaceID)
	if werr != nil {
		httputil.WriteError(w, http.StatusForbidden, werr.Error())
		return
	}

	var (
		squad SquadDef
		ok    bool
		err   error
	)
	if h.store != nil {
		if ws == "" {
			httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
			return
		}
		squad, ok, err = h.store.Get(r.Context(), ws, req.SquadID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		h.mu.RLock()
		squad, ok = h.squads[req.SquadID]
		h.mu.RUnlock()
		if ok && ws != "" && squad.WorkspaceID != "" && !strings.EqualFold(squad.WorkspaceID, ws) {
			ok = false
		}
	}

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
	ws, werr := squadWS(r, "")
	if werr != nil {
		httputil.WriteError(w, http.StatusForbidden, werr.Error())
		return
	}

	if h.store != nil {
		if ws == "" {
			httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
			return
		}
		if squadID != "" {
			sq, ok, err := h.store.Get(r.Context(), ws, squadID)
			if err != nil {
				httputil.WriteError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !ok {
				httputil.WriteError(w, http.StatusNotFound, "squad not found: "+squadID)
				return
			}
			httputil.WriteJSON(w, http.StatusOK, sq)
			return
		}
		list, err := h.store.List(r.Context(), ws)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		type squadStub struct {
			ID          string `json:"id"`
			WorkspaceID string `json:"workspace_id,omitempty"`
			Name        string `json:"name"`
		}
		stubs := make([]squadStub, 0, len(list))
		for _, sq := range list {
			stubs = append(stubs, squadStub{ID: sq.ID, WorkspaceID: sq.WorkspaceID, Name: sq.Name})
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	if squadID != "" {
		sq, ok := h.squads[squadID]
		if ok && ws != "" && sq.WorkspaceID != "" && !strings.EqualFold(sq.WorkspaceID, ws) {
			ok = false
		}
		if !ok {
			httputil.WriteError(w, http.StatusNotFound, "squad not found: "+squadID)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, sq)
		return
	}

	type squadStub struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id,omitempty"`
		Name        string `json:"name"`
	}
	stubs := make([]squadStub, 0, len(h.squads))
	for _, sq := range h.squads {
		if ws != "" && sq.WorkspaceID != "" && !strings.EqualFold(sq.WorkspaceID, ws) {
			continue
		}
		stubs = append(stubs, squadStub{ID: sq.ID, WorkspaceID: sq.WorkspaceID, Name: sq.Name})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
}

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
