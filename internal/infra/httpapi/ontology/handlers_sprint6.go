package ontology

import (
	"net/http"

	app "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// SetSprint6 wires brownfield bootstrap and quarantine promotion services.
func (h *Handlers) SetSprint6(bs *app.DeterministicBootstrapper, qp *app.QuarantinePromotionService) *Handlers {
	h.bootstrapper = bs
	h.quarantine = qp
	return h
}

// SetMiner wires quarantined LLM semantic mining for POST /tools/ontology.mine.
func (h *Handlers) SetMiner(m *app.MiningService) *Handlers {
	h.miner = m
	return h
}

// SetBrief wires proactive knowledge briefs for POST /tools/ontology.brief.
func (h *Handlers) SetBrief(b *app.BriefService) *Handlers {
	h.brief = b
	return h
}

// SetEdgeVerifier wires deterministic edge verification for POST /tools/ontology.edges-verify.
func (h *Handlers) SetEdgeVerifier(v *app.EdgeVerificationService) *Handlers {
	h.edgeVerifier = v
	return h
}

func (h *Handlers) registerSprint6(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ontology.drift-list", h.handleDriftList)
	mux.HandleFunc("POST /tools/ontology.bootstrap", h.handleBootstrap)
	mux.HandleFunc("POST /tools/ontology.quarantine-promote", h.handleQuarantinePromote)
	mux.HandleFunc("POST /tools/ontology.edges-verify", h.handleEdgesVerify)
	mux.HandleFunc("POST /tools/ontology.mine", h.handleMine)
	mux.HandleFunc("POST /tools/ontology.brief", h.handleBrief)
}

func (h *Handlers) handleDriftList(w http.ResponseWriter, r *http.Request) {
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
	edges, err := h.svc.ListDrifted(r.Context(), ws)
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"workspace_id": ws,
		"drifted":      edges,
		"count":        len(edges),
	})
}

func (h *Handlers) handleBootstrap(w http.ResponseWriter, r *http.Request) {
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
	if h.bootstrapper == nil {
		httputil.WriteJSON(w, http.StatusOK, app.BootstrapReport{WorkspaceID: ws})
		return
	}
	rep, err := h.bootstrapper.Run(r.Context(), ws)
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}

func (h *Handlers) handleQuarantinePromote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID   string `json:"workspace_id"`
		Action        string `json:"action"` // "list" | "promote" | "reject"
		NodeID        string `json:"node_id"`
		Actor         string `json:"actor"`
		TargetMergeID string `json:"target_merge_id"`
		Reason        string `json:"reason"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.quarantine == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "quarantine promotion service not configured")
		return
	}
	switch req.Action {
	case "", "list":
		nodes, err := h.quarantine.ListProposed(r.Context(), ws)
		if err != nil {
			writeOntoErr(w, err)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"workspace_id": ws, "proposed": nodes, "count": len(nodes)})
	case "promote":
		node, err := h.quarantine.Promote(r.Context(), ws, req.NodeID, req.Actor, req.TargetMergeID)
		if err != nil {
			writeOntoErr(w, err)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, node)
	case "reject":
		node, err := h.quarantine.Reject(r.Context(), ws, req.NodeID, req.Actor, req.Reason)
		if err != nil {
			writeOntoErr(w, err)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, node)
	default:
		httputil.WriteError(w, http.StatusBadRequest, "action must be list, promote, or reject")
	}
}

func (h *Handlers) handleMine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Module      string `json:"module"`
		MaxModules  int    `json:"max_modules"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.miner == nil {
		httputil.WriteJSON(w, http.StatusOK, app.MineReport{WorkspaceID: ws, InferenceAvailable: false})
		return
	}
	rep, err := h.miner.Run(r.Context(), app.MineInput{
		WorkspaceID: ws,
		Module:      req.Module,
		MaxModules:  req.MaxModules,
	})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}

func (h *Handlers) handleBrief(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Target      string `json:"target"`
		TargetKind  string `json:"target_kind"`
		MaxTokens   int    `json:"max_tokens"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.brief == nil {
		httputil.WriteJSON(w, http.StatusOK, app.KnowledgeBrief{WorkspaceID: ws, Target: req.Target})
		return
	}
	brief, err := h.brief.BuildBrief(r.Context(), app.BriefInput{
		WorkspaceID: ws,
		Target:      req.Target,
		TargetKind:  req.TargetKind,
		MaxTokens:   req.MaxTokens,
	})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, brief)
}

func (h *Handlers) handleEdgesVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID        string `json:"workspace_id"`
		DryRun             bool   `json:"dry_run"`
		IncludeImplemented bool   `json:"include_implemented"`
		NodeID             string `json:"node_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := resolveWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.edgeVerifier == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "edge verification service not configured")
		return
	}
	rep, err := h.edgeVerifier.Verify(r.Context(), app.VerifyEdgesInput{
		WorkspaceID:        ws,
		DryRun:             req.DryRun,
		IncludeImplemented: req.IncludeImplemented,
		NodeID:             req.NodeID,
	})
	if err != nil {
		writeOntoErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rep)
}
