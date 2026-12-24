package raghttp

// domainmap_suggest.go — POST /tools/domainmap.suggest-roots
// (CD-WEB-DOMAINMAP-WIZARD): deterministic project-structure detection for the
// "Gerar domain map" assisted guide. Walks the workspace directory (confined,
// bounded), proposes disjoint analysis roots via domainmap.SuggestRoots, marks
// those already registered, and attaches an optional, advisory-only AI
// refinement (never a new applied root). Nothing is written here — the wizard
// applies confirmed roots through the existing domainmap.roots-add endpoint.

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type suggestRootsReq struct {
	WorkspaceID string `json:"workspace_id"`
}

type suggestRootJSON struct {
	Path       string  `json:"path"`
	Name       string  `json:"name"`
	Language   string  `json:"language"`
	Reason     string  `json:"reason"`
	Confidence float64 `json:"confidence"`
	Registered bool    `json:"registered"`
}

// advisoryItem is one AI-advisory annotation. Kind is "exclude" (a detected
// candidate the model thinks is NOT a real source root), "add" (a root the
// deterministic pass missed) or "note". Every path is confined server-side
// before it reaches the client; the client still decides.
type advisoryItem struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Name     string `json:"name,omitempty"`
	Language string `json:"language,omitempty"`
	Message  string `json:"message"`
}

type advisoryResult struct {
	Available bool           `json:"available"`
	Reason    string         `json:"reason,omitempty"`
	Items     []advisoryItem `json:"items,omitempty"`
}

type suggestRootsResp struct {
	WorkspaceID string            `json:"workspace_id"`
	Suggestions []suggestRootJSON `json:"suggestions"`
	Registered  []domainRootJSON  `json:"registered"`
	Advisory    advisoryResult    `json:"advisory"`
}

func (h *DomainMapHandlers) handleSuggestRoots(w http.ResponseWriter, r *http.Request) {
	var req suggestRootsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.wsRepo == nil {
		httputil.WriteError(w, http.StatusInternalServerError, "workspace registry is unavailable")
		return
	}

	ws, wsErr := h.wsRepo.FindByID(r.Context(), req.WorkspaceID)
	if wsErr != nil || ws == nil || ws.Directory == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace not found or has no directory")
		return
	}

	// Confine the scan base exactly like the analyze family: prefer the
	// operator-configured analyzeBase, else treat the workspace dir as its own
	// base (canonicalizing it). A base that escapes analyzeBase is refused.
	base, cerr := confineRoot(h.analyzeBase, ws.Directory)
	if cerr != nil {
		base, cerr = confineRoot(ws.Directory, ws.Directory)
	}
	if cerr != nil {
		httputil.WriteError(w, http.StatusBadRequest, "workspace directory is invalid or out-of-base")
		return
	}

	sugs, err := domainmap.SuggestRoots(os.DirFS(base), domainmap.SuggestOptions{})
	if err != nil {
		// A walk failure is a genuine server/filesystem fault, not client
		// input — do not leak the raw error (OWASP A09).
		httputil.WriteError(w, http.StatusInternalServerError, "project structure scan failed")
		return
	}

	// Re-confine every suggested path against base before exposing it: defence
	// in depth against a symlinked subdir the pure walk could not resolve.
	safe := make([]domainmap.RootSuggestion, 0, len(sugs))
	for _, s := range sugs {
		abs := filepath.Join(base, filepath.FromSlash(s.Path))
		if _, e := confineRoot(base, abs); e != nil {
			continue
		}
		safe = append(safe, s)
	}

	registered, regErr := h.markRegistered(r, req.WorkspaceID, base, safe)
	if regErr != nil {
		// A ListRoots failure is a real repo/DB fault. Returning an empty
		// "registered" set would mask it as "nothing registered", leading the
		// user to re-add roots that already exist and hit overlap 400s — so
		// fail loudly instead (detail suppressed per OWASP A09).
		httputil.WriteError(w, http.StatusInternalServerError, "could not read registered roots")
		return
	}

	resp := suggestRootsResp{
		WorkspaceID: req.WorkspaceID,
		Suggestions: toSuggestJSON(safe),
		Registered:  registered,
		Advisory:    h.buildRootAdvisory(r, base, safe),
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// markRegistered flags suggestions whose directory matches an already-registered
// DomainRoot and returns the registered roots (for the UI's "already
// registered" section). A nil rootSvc simply yields no registrations; a
// ListRoots error is propagated (not swallowed) so the handler can 500 rather
// than present a DB fault as "nothing registered".
func (h *DomainMapHandlers) markRegistered(r *http.Request, workspaceID, base string, sugs []domainmap.RootSuggestion) ([]domainRootJSON, error) {
	if h.rootSvc == nil {
		return nil, nil
	}
	roots, err := h.rootSvc.ListRoots(r.Context(), workspaceID)
	if err != nil {
		return nil, err
	}
	regCanon := make(map[string]bool, len(roots))
	for _, rt := range roots {
		regCanon[canonPath(rt.Path)] = true
	}
	for i := range sugs {
		abs := filepath.Join(base, filepath.FromSlash(sugs[i].Path))
		if regCanon[canonPath(abs)] {
			sugs[i].Registered = true
		}
	}
	return toDomainRootJSON(roots), nil
}

// canonPath canonicalizes an absolute path for comparison, resolving symlinks
// when possible and falling back to filepath.Clean (a registry row written
// before confinement may not resolve).
func canonPath(p string) string {
	if p == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

func toSuggestJSON(sugs []domainmap.RootSuggestion) []suggestRootJSON {
	out := make([]suggestRootJSON, len(sugs))
	for i, s := range sugs {
		out[i] = suggestRootJSON{
			Path: s.Path, Name: s.Name, Language: s.Language,
			Reason: s.Reason, Confidence: s.Confidence, Registered: s.Registered,
		}
	}
	return out
}
