package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// tbDependents exposes ImpactService.Dependents — the reverse-direction
// counterpart of tbCrossImpacter's forward Impact/CrossImpact traversal.
type tbDependents interface {
	Dependents(r *http.Request, ws, fqn string, kinds []domainmap.RelationKind, maxDepth int) ([]string, error)
}

type tbDependentsAdapter struct{ svc *dmapp.ImpactService }

func (a *tbDependentsAdapter) Dependents(r *http.Request, ws, fqn string, kinds []domainmap.RelationKind, maxDepth int) ([]string, error) {
	return a.svc.Dependents(r.Context(), ws, fqn, kinds, maxDepth)
}

type dependentsReq struct {
	WorkspaceID string   `json:"workspace_id"`
	FQN         string   `json:"fqn"`
	Kinds       []string `json:"kinds"`
	MaxDepth    int      `json:"max_depth"`
}

type dependentsResp struct {
	Dependents []string `json:"dependents"`
	Notice     string   `json:"notice,omitempty"`
}

func (h *DomainMapTierBHandlers) handleDependents(w http.ResponseWriter, r *http.Request) {
	var req dependentsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.FQN == "" {
		httputil.WriteError(w, 400, "workspace_id and fqn are required")
		return
	}
	maxDepth := req.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 10
	}
	kinds := make([]domainmap.RelationKind, 0, len(req.Kinds))
	for _, k := range req.Kinds {
		kinds = append(kinds, domainmap.RelationKind(k))
	}
	dependents, err := h.dependents.Dependents(r, req.WorkspaceID, req.FQN, kinds, maxDepth)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, dependentsResp{Dependents: dependents, Notice: callNoticeFor(r.Context(), h.rootSvc, req.WorkspaceID)})
}
