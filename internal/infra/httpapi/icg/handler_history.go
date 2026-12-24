package icghttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.entity-history / icg.edge-history (W3 — EP-113 audit trail reads) ───────

type entityHistoryReq struct {
	EntityID    string `json:"entity_id"`
	Limit       int    `json:"limit"`
	Since       string `json:"since"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleEntityHistory(w http.ResponseWriter, r *http.Request) {
	var req entityHistoryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.EntityID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "entity_id is required")
		return
	}
	since, ok := parseSince(w, req.Since)
	if !ok {
		return
	}
	events, err := h.svc.EntityHistory(r.Context(), h.resolveWS(r, req.WorkspaceID), req.EntityID, req.Limit, since)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"events": events})
}

type edgeHistoryReq struct {
	EdgeID      string `json:"edge_id"`
	Limit       int    `json:"limit"`
	Since       string `json:"since"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleEdgeHistory(w http.ResponseWriter, r *http.Request) {
	var req edgeHistoryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.EdgeID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "edge_id is required")
		return
	}
	since, ok := parseSince(w, req.Since)
	if !ok {
		return
	}
	events, err := h.svc.EdgeHistory(r.Context(), h.resolveWS(r, req.WorkspaceID), req.EdgeID, req.Limit, since)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"events": events})
}

// parseSince parses an optional RFC3339 timestamp; writes 400 and returns
// ok=false on a malformed value. Empty input yields the zero time (no filter).
func parseSince(w http.ResponseWriter, raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, true
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "since must be RFC3339: "+err.Error())
		return time.Time{}, false
	}
	return t, true
}
