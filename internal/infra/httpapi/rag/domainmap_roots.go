package raghttp

// domainmap_roots.go — POST /tools/domainmap.roots-add/-list/-remove
// (EP-DOMAINMAP-MULTI-ROOT card 4): CRUD over named domain-roots, backing
// domainmap.analyze's root_name parameter (see handleAnalyze in
// domainmap.go). Extracted to its own file to keep domainmap.go under the
// 550-line limit.

import (
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type rootsAddReq struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Language    string `json:"language,omitempty"`
}

type rootsListReq struct {
	WorkspaceID string `json:"workspace_id"`
}

type rootsRemoveReq struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
}

type domainRootJSON struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Language string `json:"language,omitempty"`
}

type rootsListResp struct {
	Roots []domainRootJSON `json:"roots"`
}

func toDomainRootJSON(roots []domainmap.DomainRoot) []domainRootJSON {
	out := make([]domainRootJSON, len(roots))
	for i, r := range roots {
		out[i] = domainRootJSON{Name: r.Name, Path: r.Path, Language: r.Language}
	}
	return out
}

func (h *DomainMapHandlers) handleRootsAdd(w http.ResponseWriter, r *http.Request) {
	var req rootsAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.rootSvc == nil {
		httputil.WriteError(w, http.StatusInternalServerError, "domain root registry is unavailable")
		return
	}

	// A non-empty path must resolve to a REAL, in-base directory before
	// being persisted — the registry itself is a generic name→path store
	// with no confinement, so any handler that later trusts a registered
	// DomainRoot's Path without re-applying its own confineRoot (achado #3,
	// code review of this card: handleGenerateIgnoreFile is exactly such a
	// consumer) inherits whatever was accepted here. Empty path is left to
	// AddRoot's own ErrEmptyRootPath validation below so that error keeps
	// its specific message instead of this generic one. wsDir is tried as a
	// fallback base exactly like resolveAnalyzeOptions (CD-957 convention).
	//
	// Two accepted tradeoffs of this fix (round-1 review Minor #4):
	//   - confineRoot's canonicalDir requires the directory to ALREADY exist
	//     on disk (os.Stat + IsDir). Pre-registering a root for a
	//     not-yet-materialized directory (e.g. before cloning a submodule,
	//     or replaying a provisioning script against a fresh checkout) is no
	//     longer possible — it now 400s instead of silently registering a
	//     path that will exist later. If a "declare intent before the
	//     directory exists" workflow is needed, it needs its own carve-out,
	//     not a silent regression discovered later.
	//   - confineRoot requires a non-empty base. A deployment with
	//     analyzeBase=="" AND no resolvable wsDir (empty Workspace.Directory,
	//     or h.wsRepo==nil) can no longer register ANY root — previously
	//     this path was accepted unconfined. This matches the rest of the
	//     analyze-family handlers' existing convention (analyzeBase=="" ⇒
	//     refused), so it's a consistency fix, not a new restriction
	//     invented for this handler alone — but it IS a behavior change for
	//     any deployment that relied on the old permissive default.
	path := req.Path
	if path != "" {
		var wsDir string
		if h.wsRepo != nil {
			if ws, wsErr := h.wsRepo.FindByID(r.Context(), req.WorkspaceID); wsErr == nil && ws != nil {
				wsDir = ws.Directory
			}
		}
		cleanPath, cerr := confineRoot(h.analyzeBase, path)
		if cerr != nil && wsDir != "" {
			cleanPath, cerr = confineRoot(wsDir, path)
		}
		if cerr != nil {
			var ignoredDirErr *errRootInsideIgnoredDir
			if errors.As(cerr, &ignoredDirErr) {
				httputil.WriteError(w, http.StatusBadRequest, cerr.Error())
			} else {
				httputil.WriteError(w, http.StatusBadRequest, "path must be an existing, in-base directory")
			}
			return
		}
		path = cleanPath
		// NOTE: confineRoot's canonicalDir always returns an absolute path
		// (filepath.Abs + EvalSymlinks), so a non-empty path reaching AddRoot
		// below is now ALWAYS absolute. This makes domainmap.ErrRelativeRootPath
		// (NewDomainRoot's "path must be absolute" check) unreachable through
		// this handler: a relative req.Path like "backend" no longer 400s with
		// that specific message — it silently resolves relative to
		// analyzeBase/wsDir instead, matching resolveAnalyzeOptions's existing
		// root= semantics (round-1 review Minor #1). This is an intentional
		// consequence of choosing consistency with root= over preserving a
		// distinct diagnostic for "you gave me a relative path" — the sentinel
		// remains enforced for any OTHER caller of AddRoot/NewDomainRoot that
		// doesn't route through this confinement (see domain_root_test.go).
	}

	root, err := h.rootSvc.AddRoot(r.Context(), req.WorkspaceID, req.Name, path, req.Language)
	if err != nil {
		// Only known, client-actionable domain validation errors echo their
		// exact message; any other error (e.g. a repo/DB failure — AddRoot
		// now has 2 such paths: list existing roots for the overlap check,
		// and the Add itself) is a genuine server-side failure and must not
		// leak driver/DB detail as a 400 (OWASP A09, round-1 review Major #2
		// — the same discipline domainmap_resolve.go already applies).
		switch {
		case errors.Is(err, domainmap.ErrEmptyRootName),
			errors.Is(err, domainmap.ErrInvalidRootName),
			errors.Is(err, domainmap.ErrEmptyRootPath),
			errors.Is(err, domainmap.ErrRelativeRootPath),
			errors.Is(err, domainmap.ErrOverlappingRootPath):
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, "domain root registration failed")
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, domainRootJSON{Name: root.Name, Path: root.Path, Language: root.Language})
}

func (h *DomainMapHandlers) handleRootsList(w http.ResponseWriter, r *http.Request) {
	var req rootsListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.rootSvc == nil {
		httputil.WriteError(w, http.StatusInternalServerError, "domain root registry is unavailable")
		return
	}
	roots, err := h.rootSvc.ListRoots(r.Context(), req.WorkspaceID)
	if err != nil {
		// ListRoots has no client-input validation path — any error here is a
		// genuine repo/DB failure; never echo err.Error() (OWASP A09, round-2
		// review Major: handleRootsAdd was fixed for this in round-1, this
		// handler and handleRootsRemove were not).
		httputil.WriteError(w, http.StatusInternalServerError, "domain root list failed")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rootsListResp{Roots: toDomainRootJSON(roots)})
}

func (h *DomainMapHandlers) handleRootsRemove(w http.ResponseWriter, r *http.Request) {
	var req rootsRemoveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and name are required")
		return
	}
	if h.rootSvc == nil {
		httputil.WriteError(w, http.StatusInternalServerError, "domain root registry is unavailable")
		return
	}
	if err := h.rootSvc.RemoveRoot(r.Context(), req.WorkspaceID, req.Name); err != nil {
		if errors.Is(err, domainmap.ErrNotFound) {
			// err.Error() is NOT used here even though errors.Is matches:
			// RemoveRoot wraps the sentinel (fmt.Errorf("domain_root_service:
			// remove: %w", err)), so err.Error() would still leak the
			// internal layer/method prefix (round-3 review Major — the
			// wrapped-sentinel case is a different leak than the generic
			// repo-error case below, and errors.Is matching does not mean
			// the message is safe to echo).
			httputil.WriteError(w, http.StatusNotFound, "domain root not found")
			return
		}
		// Any other error is a genuine repo/DB failure; never echo
		// err.Error() (OWASP A09, round-2 review Major).
		httputil.WriteError(w, http.StatusInternalServerError, "domain root removal failed")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
