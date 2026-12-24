package raghttp

// domainmap_analyzeall_resolve.go — resolveAnalyzeAllTargets is the single
// source of truth for turning a workspace's registered DomainRoots (or its
// bare workspace directory, when none are registered) into a confined,
// ready-to-analyze target list. Shared by handleAnalyzeAll (sync) and
// handleAnalyzeAllAsync so the two never drift on mode validation, the
// workspace-directory fallback, or confineRoot — the exact drift class
// resolveAnalyzeOptions (domainmap_resolve.go) already exists to close for
// the single-root callers. handleAnalyzeAll/handleAnalyzeAllAsync remain the
// deliberate carve-out documented there: they iterate N registered
// DomainRoots and inherit Language directly from the registry, so folding
// them into resolveAnalyzeOptions would not remove duplication.

import (
	"context"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// resolvedAnalyzeAllTarget is one already-confined (root, mode) analyze
// target, ready to pass into AnalyzeService.Analyze (sync) or
// AnalyzeAllJobManager.Start (async).
type resolvedAnalyzeAllTarget struct {
	Name           string
	Root           string
	Language       string
	Mode           domainmap.ExtractMode
	IgnorePatterns []string
	// ResolveError is set instead of Root when confineRoot rejected this
	// target's path. Callers must skip analyzing it and report ResolveError
	// verbatim as that target's failure — set once here so sync and async
	// report byte-identical messages for the same bad input.
	ResolveError string
}

// resolveAnalyzeAllTargets normalises modes, resolves registered DomainRoots
// (or falls back to the workspace directory when none are registered), and
// confines each root. httpStatus == 0 means success; otherwise errMsg is the
// caller-facing message for that status.
func resolveAnalyzeAllTargets(
	ctx context.Context,
	rootSvc *dmapp.DomainRootService,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase, workspaceID string,
	rawModes []string,
) (targets []resolvedAnalyzeAllTarget, httpStatus int, errMsg string) {
	if workspaceID == "" {
		return nil, http.StatusBadRequest, "workspace_id is required"
	}
	if rootSvc == nil {
		return nil, http.StatusInternalServerError, "domain root registry is unavailable"
	}

	// Normalise "" to syntax explicitly (matching handleAnalyze) and reject
	// unknown modes up front — an unvalidated typo would otherwise flow into
	// ComputeScopeKey and mint a phantom scope that no legitimate re-analyze
	// ever revisits, silently duplicating every root's entity layer.
	modes := make([]domainmap.ExtractMode, 0, len(rawModes))
	for _, m := range rawModes {
		mode := domainmap.ExtractMode(m)
		if mode == "" {
			mode = domainmap.ExtractModeSyntax
		}
		if !domainmap.IsValidExtractMode(mode) {
			return nil, http.StatusBadRequest, "invalid mode: " + m
		}
		modes = append(modes, mode)
	}

	rawTargets, err := dmapp.ResolveAnalyzeAllTargets(ctx, rootSvc, workspaceID, modes)
	if err != nil {
		return nil, domainErr(err), err.Error()
	}

	// Same confineRoot fallback chain as handleAnalyze: operator-configured
	// base first, then the registered workspace's own directory.
	var wsDir string
	if wsRepo != nil {
		if ws, wsErr := wsRepo.FindByID(ctx, workspaceID); wsErr == nil && ws != nil {
			wsDir = ws.Directory
		}
	}

	// No domain-roots registered: fall back to the workspace's own directory
	// (one target per requested mode, Language="" — identical scope_key to
	// what a bare handleAnalyze root= call with no language would produce).
	// Without this, every pre-existing workspace (none have registered a
	// DomainRoot yet) silently gets an empty, misleading 200 response.
	if len(rawTargets) == 0 {
		if wsDir == "" {
			return nil, http.StatusBadRequest, "no domain-roots registered and workspace has no directory (register one via domainmap.roots-add)"
		}
		if len(modes) == 0 {
			modes = []domainmap.ExtractMode{domainmap.ExtractModeSyntax}
		}
		for _, mode := range modes {
			rawTargets = append(rawTargets, dmapp.AnalyzeTarget{Name: "<workspace-directory>", Path: wsDir, Mode: mode})
		}
	}

	targets = make([]resolvedAnalyzeAllTarget, 0, len(rawTargets))
	for _, tg := range rawTargets {
		cleanRoot, cerr := confineRoot(analyzeBase, tg.Path)
		if cerr != nil && wsDir != "" {
			cleanRoot, cerr = confineRoot(wsDir, tg.Path)
		}
		if cerr != nil {
			// Recorded as a resolve-time failure rather than aborting the whole
			// batch over one bad target — mirrors handleAnalyzeAll's original
			// per-target error item exactly (same message text), just computed
			// once here so sync and async callers report it identically.
			targets = append(targets, resolvedAnalyzeAllTarget{
				Name: tg.Name, Language: tg.Language, Mode: tg.Mode,
				ResolveError: "invalid or out-of-base root: " + tg.Path,
			})
			continue
		}
		targets = append(targets, resolvedAnalyzeAllTarget{
			Name:           tg.Name,
			Root:           cleanRoot,
			Language:       tg.Language,
			Mode:           tg.Mode,
			IgnorePatterns: readDomainAndRagIgnore(cleanRoot),
		})
	}

	return targets, 0, ""
}
