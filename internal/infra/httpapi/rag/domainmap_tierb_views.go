package raghttp

// domainmap_tierb_views.go — contract-register/contract-list/views/view-get
// handlers, split out of domainmap_tierb.go (round-2 review of
// CD-DOMAINMAP-ANALYZE-CALLER-PARITY, Major #7) to keep the 550-LOC
// guardrail headroom instead of sitting exactly at the ceiling.

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type contractRegisterReq struct {
	WorkspaceID  string            `json:"workspace_id"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	InterfaceFQN string            `json:"interface_fqn"`
	Metadata     map[string]string `json:"metadata"`
}

func (h *DomainMapTierBHandlers) handleContractRegister(w http.ResponseWriter, r *http.Request) {
	var req contractRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.ID == "" || req.Name == "" || req.InterfaceFQN == "" {
		httputil.WriteError(w, 400, "workspace_id, id, name and interface_fqn are required")
		return
	}
	c := domainmap.Contract{
		ID:           req.ID,
		WorkspaceID:  req.WorkspaceID,
		Name:         req.Name,
		InterfaceFQN: req.InterfaceFQN,
		Metadata:     req.Metadata,
	}
	if err := h.contractRepo.Save(r.Context(), c); err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, map[string]string{"id": c.ID})
}

func (h *DomainMapTierBHandlers) handleContractList(w http.ResponseWriter, r *http.Request) {
	var req workspaceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	contracts, err := h.contractRepo.List(r.Context(), req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, map[string]any{"contracts": contracts})
}

func (h *DomainMapTierBHandlers) handleViews(w http.ResponseWriter, r *http.Request) {
	var req workspaceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	views, err := h.viewRepo.List(r.Context(), req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, map[string]any{"views": views})
}

func (h *DomainMapTierBHandlers) handleViewGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Name        string `json:"name"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Name == "" {
		httputil.WriteError(w, 400, "workspace_id and name are required")
		return
	}
	v, err := h.viewRepo.Get(r.Context(), req.Name, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, v)
}
