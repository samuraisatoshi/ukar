package kbhttp

import (
	"errors"
	"net/http"

	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// RoadmapServices bundles the per-workspace roadmap services produced by the
// factory. Built per-request so every read/write is scoped to the caller's
// workspace (CD-742: roadmap_items/releases PK is composite (id, workspace_id)).
type RoadmapServices struct {
	Rel  *apprd.ReleaseService
	Item *apprd.RoadmapItemService
	View *apprd.RoadmapViewService
	Cost *apprd.RoadmapCostService
}

// RoadmapHandlers dispatches POST /tools/roadmap.* requests.
type RoadmapHandlers struct {
	svcFor func(ws string) RoadmapServices
	bootWS string
}

// NewRoadmapHandlers constructs RoadmapHandlers from a per-workspace service
// factory and the boot-time default workspace (read fallback).
func NewRoadmapHandlers(svcFor func(ws string) RoadmapServices, bootWS string) *RoadmapHandlers {
	return &RoadmapHandlers{svcFor: svcFor, bootWS: bootWS}
}

// Register attaches every roadmap tool endpoint to mux.
func (h *RoadmapHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/roadmap.release-create", h.handleReleaseCreate)
	mux.HandleFunc("POST /tools/roadmap.release-get", h.handleReleaseGet)
	mux.HandleFunc("POST /tools/roadmap.release-list", h.handleReleaseList)
	mux.HandleFunc("POST /tools/roadmap.release-update", h.handleReleaseUpdate)
	mux.HandleFunc("POST /tools/roadmap.release-delete", h.handleReleaseDelete)
	mux.HandleFunc("POST /tools/roadmap.item-create", h.handleItemCreate)
	mux.HandleFunc("POST /tools/roadmap.item-get", h.handleItemGet)
	mux.HandleFunc("POST /tools/roadmap.item-list", h.handleItemList)
	mux.HandleFunc("POST /tools/roadmap.item-update", h.handleItemUpdate)
	mux.HandleFunc("POST /tools/roadmap.item-complete", h.handleItemComplete)
	mux.HandleFunc("POST /tools/roadmap.item-add-epic", h.handleItemAddEpic)
	mux.HandleFunc("POST /tools/roadmap.view", h.handleView)
	mux.HandleFunc("POST /tools/roadmap.cost-rollup", h.handleCostRollup)
}

// ---------------------------------------------------------------------------
// Release handlers
// ---------------------------------------------------------------------------

func (h *RoadmapHandlers) handleReleaseCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspaceId"`
		Title       string `json:"title"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	// CT-743-1: header fallback for session workspace; never silent boot fallback.
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK || req.Title == "" || req.Version == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId, title and version are required")
		return
	}
	rel, err := h.svcFor(ws).Rel.Create(r.Context(), ws, req.Title, req.Version, req.Description)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"id": rel.ID})
}

func (h *RoadmapHandlers) handleReleaseGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	rel, err := h.svcFor(ws).Rel.Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, roadmapErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": rel})
}

func (h *RoadmapHandlers) handleReleaseList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	releases, err := h.svcFor(ws).Rel.List(r.Context(), ws)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": releases, "total": len(releases)})
}

func (h *RoadmapHandlers) handleReleaseUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Version     string `json:"version"`
		Status      string `json:"status"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	if err := h.svcFor(ws).Rel.Update(r.Context(), req.ID, req.Title, req.Description, req.Version, req.Status); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *RoadmapHandlers) handleReleaseDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	if err := h.svcFor(ws).Rel.Delete(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

// ---------------------------------------------------------------------------
// Item handlers
// ---------------------------------------------------------------------------

func (h *RoadmapHandlers) handleItemCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspaceId"`
		ReleaseID   string `json:"releaseId"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	// CT-743-1: header fallback for session workspace; never silent boot fallback.
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK || req.ReleaseID == "" || req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId, releaseId and title are required")
		return
	}
	item, err := h.svcFor(ws).Item.Create(r.Context(), ws, req.ReleaseID, req.Title, req.Description)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"id": item.ID})
}

func (h *RoadmapHandlers) handleItemGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	item, err := h.svcFor(ws).Item.Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, roadmapErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": item})
}

func (h *RoadmapHandlers) handleItemList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ReleaseID   string `json:"releaseId"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ReleaseID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "releaseId is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	items, err := h.svcFor(ws).Item.List(r.Context(), req.ReleaseID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": items, "total": len(items)})
}

func (h *RoadmapHandlers) handleItemUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Status      string `json:"status"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	if err := h.svcFor(ws).Item.Update(r.Context(), req.ID, req.Title, req.Description, req.Status); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *RoadmapHandlers) handleItemComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	if err := h.svcFor(ws).Item.Complete(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *RoadmapHandlers) handleItemAddEpic(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		EpicID      string `json:"epicId"`
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.EpicID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and epicId are required")
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	if err := h.svcFor(ws).Item.AddEpic(r.Context(), req.ID, req.EpicID); err != nil {
		httputil.WriteError(w, roadmapErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

// ---------------------------------------------------------------------------
// View handler
// ---------------------------------------------------------------------------

func (h *RoadmapHandlers) handleView(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	view, err := h.svcFor(ws).View.View(r.Context(), ws)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": view})
}

func (h *RoadmapHandlers) handleCostRollup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspaceId"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, wsOK := resolveWriteWS(r, req.WorkspaceID)
	if !wsOK {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	cost := h.svcFor(ws).Cost
	if cost == nil {
		httputil.WriteError(w, http.StatusInternalServerError, "cost rollup not configured")
		return
	}
	rollup, err := cost.Rollup(r.Context(), ws)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": rollup})
}

// roadmapErr maps roadmap domain sentinels to HTTP status codes.
// not-found -> 404; everything else -> 500.
func roadmapErr(err error) int {
	if errors.Is(err, roadmap.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}
