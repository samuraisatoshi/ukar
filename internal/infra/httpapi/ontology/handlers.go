package ontology

import (
	"errors"
	"net/http"
	"strings"

	app "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// Handlers dispatches /tools/ontology.* HTTP requests.
type Handlers struct {
	svc          *app.Service
	bootstrapper *app.DeterministicBootstrapper
	quarantine   *app.QuarantinePromotionService
	edgeVerifier *app.EdgeVerificationService
	miner        *app.MiningService
	brief        *app.BriefService
}

// NewHandlers constructs Handlers backed by svc.
func NewHandlers(svc *app.Service) *Handlers {
	return &Handlers{svc: svc}
}

// Register attaches all ontology HTTP endpoints to mux.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ontology.node-upsert", h.handleNodeUpsert)
	mux.HandleFunc("POST /tools/ontology.edge-link", h.handleEdgeLink)
	mux.HandleFunc("POST /tools/ontology.edge-unlink", h.handleEdgeUnlink)
	mux.HandleFunc("POST /tools/ontology.lineage", h.handleLineage)
	mux.HandleFunc("POST /tools/ontology.query", h.handleQuery)
	mux.HandleFunc("POST /tools/ontology.summary", h.handleSummary)
	h.registerSprint6(mux)
	h.registerGraph(mux)
}

func resolveWS(r *http.Request, bodyWS string) (string, bool) {
	ws := strings.TrimSpace(bodyWS)
	if ws == "" {
		ws = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	}
	if ws == "" {
		return "", false
	}
	return ws, true
}

func writeOntoErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		httputil.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrEdgeConflict):
		httputil.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrEmptyWorkspace),
		errors.Is(err, domain.ErrEmptyID),
		errors.Is(err, domain.ErrEmptyTitle),
		errors.Is(err, domain.ErrInvalidNodeKind),
		errors.Is(err, domain.ErrInvalidEdgeKind),
		errors.Is(err, domain.ErrInvalidEndpointKind),
		errors.Is(err, domain.ErrInvalidStatus),
		errors.Is(err, domain.ErrInvalidProvenance),
		errors.Is(err, domain.ErrInvalidCriticality),
		errors.Is(err, domain.ErrSelfEdge),
		errors.Is(err, domain.ErrTBoxViolation):
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

func (h *Handlers) handleNodeUpsert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string            `json:"id"`
		WorkspaceID string            `json:"workspace_id"`
		Kind        string            `json:"kind"`
		Title       string            `json:"title"`
		Description string            `json:"description"`
		Status      string            `json:"status"`
		Criticality string            `json:"criticality"`
		Owner       string            `json:"owner"`
		Metadata    map[string]string `json:"metadata"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	node, err := h.svc.UpsertNode(r.Context(), app.UpsertNodeInput{
		ID:          req.ID,
		WorkspaceID: ws,
		Kind:        domain.NodeKind(req.Kind),
		Title:       req.Title,
		Description: req.Description,
		Status:      domain.LifecycleStatus(req.Status),
		Criticality: domain.Criticality(req.Criticality),
		Owner:       req.Owner,
		Metadata:    req.Metadata,
	})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, node)
}

func (h *Handlers) handleEdgeLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string            `json:"id"`
		WorkspaceID string            `json:"workspace_id"`
		FromKind    string            `json:"from_kind"`
		FromID      string            `json:"from_id"`
		ToKind      string            `json:"to_kind"`
		ToID        string            `json:"to_id"`
		Kind        string            `json:"kind"`
		Status      string            `json:"status"`
		Provenance  string            `json:"provenance"`
		Confidence  float32           `json:"confidence"`
		EvidenceRef string            `json:"evidence_ref"`
		TargetHash  string            `json:"target_hash"`
		Metadata    map[string]string `json:"metadata"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	edge, err := h.svc.LinkEdge(r.Context(), app.LinkEdgeInput{
		ID:          req.ID,
		WorkspaceID: ws,
		FromKind:    domain.EndpointKind(req.FromKind),
		FromID:      req.FromID,
		ToKind:      domain.EndpointKind(req.ToKind),
		ToID:        req.ToID,
		Kind:        domain.RelationKind(req.Kind),
		Status:      domain.LifecycleStatus(req.Status),
		Provenance:  domain.Provenance(req.Provenance),
		Confidence:  req.Confidence,
		EvidenceRef: req.EvidenceRef,
		TargetHash:  req.TargetHash,
		Metadata:    req.Metadata,
	})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, edge)
}

func (h *Handlers) handleEdgeUnlink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if err := h.svc.UnlinkEdge(r.Context(), ws, req.ID); err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": req.ID, "deleted": true})
}

func (h *Handlers) handleLineage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		RootKind    string `json:"root_kind"`
		RootID      string `json:"root_id"`
		Direction   string `json:"direction"`
		MaxDepth    int    `json:"max_depth"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	rk := domain.EndpointKind(req.RootKind)
	if rk == "" {
		rk = domain.EndpointOntology
	}
	res, err := h.svc.Lineage(r.Context(), ws, rk, req.RootID, domain.LineageDirection(req.Direction), req.MaxDepth)
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handlers) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Kind        string `json:"kind"`
		Status      string `json:"status"`
		Criticality string `json:"criticality"`
		Query       string `json:"query"`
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
	nodes, err := h.svc.QueryNodes(r.Context(), ws, domain.NodeFilter{
		Kind:        domain.NodeKind(req.Kind),
		Status:      domain.LifecycleStatus(req.Status),
		Criticality: domain.Criticality(req.Criticality),
		Query:       req.Query,
		Limit:       req.Limit,
	})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "total": len(nodes)})
}

func (h *Handlers) handleSummary(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	sum, err := h.svc.Summary(r.Context(), ws)
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sum)
}
