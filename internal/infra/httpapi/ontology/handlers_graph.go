package ontology

import (
	"net/http"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

func (h *Handlers) registerGraph(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ontology.graph-export", h.handleGraphExport)
}

func (h *Handlers) handleGraphExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Limit       int    `json:"limit"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	limit := req.Limit
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	nodes, err := h.svc.QueryNodes(r.Context(), ws, domain.NodeFilter{Limit: limit})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	edges, err := h.svc.ListEdges(r.Context(), ws, domain.EdgeFilter{Limit: limit * 2})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	drifted, err := h.svc.ListDrifted(r.Context(), ws)
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	summary, err := h.svc.Summary(r.Context(), ws)
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"workspace_id": ws,
		"nodes":        nodes,
		"edges":        edges,
		"drifted":      drifted,
		"summary":      summary,
	})
}
