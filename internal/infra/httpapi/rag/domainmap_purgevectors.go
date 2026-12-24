package raghttp

// domainmap_purgevectors.go — POST /tools/domainmap.purge-ghost-vectors
// (CD-DOMAINMAP-RESET-SCOPED). Rules and decisions live in
// 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const (
	purgePreviewNote = "Preview only: nothing was removed. Repeat with apply=true to remove these ghost vectors."
	purgeAppliedNote = "Removed. Only vectors whose entity no longer exists were touched; vault, kb and tip vectors and other workspaces are never affected."
	purgeMoreNote    = " The per-run cap was reached: call again to continue."
)

// vectorsJSON is the ghost-vector count shared by every endpoint that purges.
type vectorsJSON struct {
	EntityVectors int64 `json:"entity_vectors"`
	CorpusVectors int64 `json:"corpus_vectors"`
	Total         int64 `json:"total"`
	More          bool  `json:"more"`
}

func toVectorsJSON(r *domainmap.VectorPurgeReport) *vectorsJSON {
	if r == nil {
		return nil
	}
	return &vectorsJSON{EntityVectors: r.EntityVectors, CorpusVectors: r.CorpusVectors, Total: r.Total(), More: r.More}
}

// purgeFailedNote is the answer to a removal that committed while the purge after it failed.
// It travels in a 200: the removal is not a failure (a 5xx would invite a blind retry of a
// destructive call, and the HTTP layer masks 5xx bodies).
const purgeFailedNote = " The removal was committed, but purging the ghost vectors failed. Run domainmap.purge-ghost-vectors with apply=true to finish; it is safe to repeat."

// DomainMapPurgeVectorsHandlers serves domainmap.purge-ghost-vectors.
type DomainMapPurgeVectorsHandlers struct {
	purger domainmap.VectorPurger
	wsRepo wsdomain.WorkspaceRepository
}

// NewDomainMapPurgeVectorsHandlers wires the purger; wsRepo only provides the 404 for
// an unknown workspace and may be nil.
func NewDomainMapPurgeVectorsHandlers(purger domainmap.VectorPurger, wsRepo wsdomain.WorkspaceRepository) *DomainMapPurgeVectorsHandlers {
	return &DomainMapPurgeVectorsHandlers{purger: purger, wsRepo: wsRepo}
}

// Register attaches the endpoint to mux.
func (h *DomainMapPurgeVectorsHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.purge-ghost-vectors", h.handlePurge)
}

type purgeVectorsReq struct {
	WorkspaceID string `json:"workspace_id"`
	Apply       bool   `json:"apply"`
}

type purgeVectorsResp struct {
	WorkspaceID string `json:"workspace_id"`
	Applied     bool   `json:"applied"`
	vectorsJSON
	Note string `json:"note"`
}

func (h *DomainMapPurgeVectorsHandlers) handlePurge(w http.ResponseWriter, r *http.Request) {
	var req purgeVectorsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.purger == nil {
		httputil.WriteError(w, http.StatusInternalServerError, "ghost-vector purge is unavailable")
		return
	}
	if h.wsRepo != nil {
		ws, err := h.wsRepo.FindByID(r.Context(), req.WorkspaceID)
		if errors.Is(err, wsdomain.ErrNotFound) || (err == nil && ws == nil) {
			httputil.WriteError(w, http.StatusNotFound, "workspace not found")
			return
		}
		if err != nil {
			// Never echo err: it can carry driver detail (OWASP A09).
			httputil.WriteError(w, http.StatusInternalServerError, "workspace lookup failed")
			return
		}
	}
	report, err := h.purger.PurgeGhostVectors(r.Context(), req.WorkspaceID, req.Apply)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError,
			fmt.Sprintf("ghost-vector purge failed after removing %d vectors; calling again continues", report.Total()))
		return
	}
	note := purgePreviewNote
	if report.Applied {
		note = purgeAppliedNote
	}
	if report.More {
		note += purgeMoreNote
	}
	httputil.WriteJSON(w, http.StatusOK, purgeVectorsResp{
		WorkspaceID: report.WorkspaceID,
		Applied:     report.Applied,
		vectorsJSON: *toVectorsJSON(&report),
		Note:        note,
	})
}
