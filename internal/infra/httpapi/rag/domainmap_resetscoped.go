package raghttp

// domainmap_resetscoped.go — the selector branch of POST /tools/domainmap.reset
// (CD-DOMAINMAP-RESET-SCOPED). Rules and decisions live in
// 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.

import (
	"errors"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// resetReq is the body of domainmap.reset. workspace_id alone resets the whole workspace;
// the PRESENCE of any other key (even empty, even apply=false) makes it a scoped reset, which
// then needs root or root_name, so no stray key can ever turn into a full reset.
type resetReq struct {
	WorkspaceID string  `json:"workspace_id"`
	Root        *string `json:"root"`
	RootName    *string `json:"root_name"`
	Language    *string `json:"language"`
	Mode        *string `json:"mode"`
	Apply       *bool   `json:"apply"`
}

func (q resetReq) scoped() bool {
	return q.Root != nil || q.RootName != nil || q.Language != nil || q.Mode != nil || q.Apply != nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (q resetReq) selector() dmapp.RootSelector {
	return dmapp.RootSelector{Root: deref(q.Root), RootName: deref(q.RootName), Language: deref(q.Language), Mode: deref(q.Mode)}
}

func (q resetReq) applyFlag() bool { return q.Apply != nil && *q.Apply }

// resetResp is the answer of a full reset. PurgeFailed marks a reset whose removal committed
// while the ghost-vector purge after it failed (see purgeFailedNote).
type resetResp struct {
	Reset       bool         `json:"reset"`
	Vectors     *vectorsJSON `json:"vectors,omitempty"`
	PurgeFailed bool         `json:"purge_failed,omitempty"`
	Note        string       `json:"note,omitempty"`
}

// DomainMapScopedResetHandlers serves the scoped branch of domainmap.reset.
type DomainMapScopedResetHandlers struct {
	svc *dmapp.ScopedResetService
}

// NewDomainMapScopedResetHandlers composes the scoped-reset service with the same
// infrastructure pieces as the orphan-layer prune.
func NewDomainMapScopedResetHandlers(
	scopes domainmap.ScopeStateRepo,
	roots *dmapp.DomainRootService,
	wsRepo wsdomain.WorkspaceRepository,
	pruner domainmap.OrphanScopePruner,
) *DomainMapScopedResetHandlers {
	return &DomainMapScopedResetHandlers{
		svc: dmapp.NewScopedResetService(scopes, rootsLister(roots), workspaceDirLookup(wsRepo), canonicalDir, pruner),
	}
}

// SetVectorPurger wires the ghost-vector purge that follows an apply.
func (h *DomainMapScopedResetHandlers) SetVectorPurger(p domainmap.VectorPurger) {
	h.svc.SetVectorPurger(p)
}

// SetScopedReset enables the selector branch of domainmap.reset.
func (h *DomainMapTierBHandlers) SetScopedReset(s *DomainMapScopedResetHandlers) {
	h.scopedReset = s
}

func (h *DomainMapScopedResetHandlers) serve(w http.ResponseWriter, r *http.Request, req resetReq) {
	report, err := h.svc.Run(r.Context(), req.WorkspaceID, req.selector(), req.applyFlag())
	switch {
	case err == nil:
		httputil.WriteJSON(w, http.StatusOK, toPruneScopesResp(report))
	case errors.Is(err, dmapp.ErrRootSelectorInvalid):
		httputil.WriteError(w, http.StatusBadRequest, "give exactly one of root or root_name; mode, when given, must be syntax or type_check")
	case errors.Is(err, dmapp.ErrRootSelectorUnknown):
		httputil.WriteError(w, http.StatusNotFound, "no registered root matches the selector; roots that are no longer registered are removed by domainmap.prune-orphan-scopes")
	case errors.Is(err, domainmap.ErrNotFound):
		httputil.WriteError(w, http.StatusNotFound, "workspace not found")
	case errors.Is(err, domainmap.ErrPruneConflict):
		w.Header().Set("Retry-After", pruneRetryAfterSeconds)
		httputil.WriteError(w, http.StatusConflict, "an analysis of this workspace is writing; nothing was removed, retry shortly")
	case errors.Is(err, domainmap.ErrVectorPurgeFailed):
		httputil.WriteJSON(w, http.StatusOK, withPurgeFailed(toPruneScopesResp(report)))
	case errors.Is(err, dmapp.ErrOrphanScopeUnavailable):
		httputil.WriteError(w, http.StatusInternalServerError, "scoped reset is unavailable")
	default:
		// Never echo err: it can carry driver or path detail (OWASP A09).
		httputil.WriteError(w, http.StatusInternalServerError, "scoped reset failed")
	}
}
