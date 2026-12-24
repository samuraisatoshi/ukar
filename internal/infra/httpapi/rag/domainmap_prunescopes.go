package raghttp

// domainmap_prunescopes.go — POST /tools/domainmap.prune-orphan-scopes
// (CD-DOMAINMAP-ORPHAN-SCOPE-GC). Rules and decisions live in
// 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.

import (
	"context"
	"errors"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const (
	pruneRetryAfterSeconds = "10"
	prunePreviewNote       = "Preview only: nothing was removed. Repeat with apply=true to remove these layers."
	pruneAppliedNote       = "Removed. The ghost vectors of the removed entities were purged in the same call (see vectors)."
	pruneBlockedNote       = " Blocked layers were kept: a surviving layer was analyzed no later than they were, so an entity shared by name could still point at their files. Re-analyze the roots listed under reanalyze (domainmap.analyze-all-async) and run this again."
)

// DomainMapPruneScopesHandlers serves domainmap.prune-orphan-scopes.
type DomainMapPruneScopesHandlers struct {
	svc *dmapp.OrphanScopeService
}

// NewDomainMapPruneScopesHandlers composes the orphan-scope service with the
// infrastructure pieces it needs (workspace directory lookup, symlink
// resolution). roots or wsRepo being nil leaves the endpoint answering 500.
func NewDomainMapPruneScopesHandlers(
	scopes domainmap.ScopeStateRepo,
	roots *dmapp.DomainRootService,
	wsRepo wsdomain.WorkspaceRepository,
	pruner domainmap.OrphanScopePruner,
) *DomainMapPruneScopesHandlers {
	return &DomainMapPruneScopesHandlers{
		svc: dmapp.NewOrphanScopeService(scopes, rootsLister(roots), workspaceDirLookup(wsRepo), canonicalDir, pruner),
	}
}

// SetVectorPurger wires the ghost-vector purge that follows an apply.
func (h *DomainMapPruneScopesHandlers) SetVectorPurger(p domainmap.VectorPurger) {
	h.svc.SetVectorPurger(p)
}

// rootsLister avoids a typed-nil interface when the root service is not wired.
func rootsLister(roots *dmapp.DomainRootService) dmapp.OrphanScopeRoots {
	if roots == nil {
		return nil
	}
	return roots
}

// workspaceDirLookup resolves a workspace's directory; a missing workspace is
// domainmap.ErrNotFound.
func workspaceDirLookup(wsRepo wsdomain.WorkspaceRepository) dmapp.WorkspaceDirLookup {
	return func(ctx context.Context, workspaceID string) (string, error) {
		if wsRepo == nil {
			return "", dmapp.ErrOrphanScopeUnavailable
		}
		ws, err := wsRepo.FindByID(ctx, workspaceID)
		if errors.Is(err, wsdomain.ErrNotFound) || (err == nil && ws == nil) {
			return "", domainmap.ErrNotFound
		}
		if err != nil {
			return "", err
		}
		return ws.Directory, nil
	}
}

// Register attaches the endpoint to mux.
func (h *DomainMapPruneScopesHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.prune-orphan-scopes", h.handlePrune)
}

type pruneScopesReq struct {
	WorkspaceID string `json:"workspace_id"`
	Apply       bool   `json:"apply"`
}

type pruneLayerJSON struct {
	Root      string `json:"root"`
	Language  string `json:"language"`
	Mode      string `json:"mode"`
	Files     int    `json:"files"`
	Entities  int    `json:"entities"`
	Relations int    `json:"relations"`
}

type pruneTotalsJSON struct {
	Layers    int `json:"layers"`
	Blocked   int `json:"blocked"`
	Files     int `json:"files"`
	Entities  int `json:"entities"`
	Relations int `json:"relations"`
}

type pruneRefJSON struct {
	Root     string `json:"root"`
	Language string `json:"language"`
	Mode     string `json:"mode"`
}

type pruneBlockedJSON struct {
	pruneRefJSON
	Reanalyze []pruneRefJSON `json:"reanalyze"`
}

type pruneScopesResp struct {
	WorkspaceID string             `json:"workspace_id"`
	Applied     bool               `json:"applied"`
	Layers      []pruneLayerJSON   `json:"layers"`
	Blocked     []pruneBlockedJSON `json:"blocked"`
	Totals      pruneTotalsJSON    `json:"totals"`
	Note        string             `json:"note"`
	Vectors     *vectorsJSON       `json:"vectors,omitempty"`
	PurgeFailed bool               `json:"purge_failed,omitempty"`
}

func toPruneRef(l domainmap.LayerRef) pruneRefJSON {
	return pruneRefJSON{Root: l.Root, Language: l.Language, Mode: string(l.Mode)}
}

func toPruneScopesResp(r domainmap.OrphanPruneReport) pruneScopesResp {
	layers := make([]pruneLayerJSON, 0, len(r.Layers))
	for _, l := range r.Layers {
		layers = append(layers, pruneLayerJSON{
			Root: l.Root, Language: l.Language, Mode: string(l.Mode),
			Files: l.Files, Entities: l.Entities, Relations: l.Relations,
		})
	}
	blocked := make([]pruneBlockedJSON, 0, len(r.Blocked))
	for _, b := range r.Blocked {
		refs := make([]pruneRefJSON, 0, len(b.Reanalyze))
		for _, s := range b.Reanalyze {
			refs = append(refs, toPruneRef(s))
		}
		blocked = append(blocked, pruneBlockedJSON{pruneRefJSON: toPruneRef(b.LayerRef), Reanalyze: refs})
	}
	note := prunePreviewNote
	if r.Applied {
		note = pruneAppliedNote
	}
	if len(blocked) > 0 {
		note += pruneBlockedNote
	}
	return pruneScopesResp{
		WorkspaceID: r.WorkspaceID,
		Applied:     r.Applied,
		Layers:      layers,
		Blocked:     blocked,
		Totals:      pruneTotalsJSON{Layers: len(layers), Blocked: len(blocked), Files: r.Files, Entities: r.Entities, Relations: r.Relations},
		Note:        note,
		Vectors:     toVectorsJSON(r.Vectors),
	}
}

// withPurgeFailed marks a response whose removal committed while the purge after it failed.
func withPurgeFailed(r pruneScopesResp) pruneScopesResp {
	r.PurgeFailed = true
	r.Note += purgeFailedNote
	return r
}

func (h *DomainMapPruneScopesHandlers) handlePrune(w http.ResponseWriter, r *http.Request) {
	var req pruneScopesReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	report, err := h.svc.Run(r.Context(), req.WorkspaceID, req.Apply)
	switch {
	case err == nil:
		httputil.WriteJSON(w, http.StatusOK, toPruneScopesResp(report))
	case errors.Is(err, domainmap.ErrNotFound):
		httputil.WriteError(w, http.StatusNotFound, "workspace not found")
	case errors.Is(err, domainmap.ErrPruneConflict):
		w.Header().Set("Retry-After", pruneRetryAfterSeconds)
		httputil.WriteError(w, http.StatusConflict, "an analysis of this workspace is writing; nothing was removed, retry shortly")
	case errors.Is(err, domainmap.ErrVectorPurgeFailed):
		httputil.WriteJSON(w, http.StatusOK, withPurgeFailed(toPruneScopesResp(report)))
	case errors.Is(err, dmapp.ErrOrphanScopeUnavailable):
		httputil.WriteError(w, http.StatusInternalServerError, "orphan-scope pruning is unavailable")
	default:
		// Never echo err: it can carry driver or path detail (OWASP A09).
		httputil.WriteError(w, http.StatusInternalServerError, "orphan-scope prune failed")
	}
}
