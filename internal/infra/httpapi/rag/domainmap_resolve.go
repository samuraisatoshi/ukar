package raghttp

// domainmap_resolve.go — resolveAnalyzeOptions is the single source of truth
// for building a domainmap.ExtractOptions from raw HTTP request fields,
// shared by every entry point that ends up calling AnalyzeService.Analyze:
// handleAnalyze (sync), handleAnalyzeAsync, and handleEntityEnrich
// (CD-DOMAINMAP-ANALYZE-CALLER-PARITY). Before this file existed, each
// handler built ExtractOptions independently and drifted — most seriously,
// handleEntityEnrich skipped confineRoot entirely (a path-confinement
// bypass, OWASP A01/A05) and computed a different ComputeScopeKey than the
// other two for the identical physical root. These 3 callers MUST route
// through this function; reintroducing inline construction for any of them
// is exactly the bug class this file exists to close. handleAnalyzeAll
// (domainmap_analyzeall.go) is a deliberate carve-out, NOT drift: it
// iterates N already-registered DomainRoots and inherits Language directly
// from each target's registry entry (name-authoritative, like root_name),
// applying its own confineRoot per target — it does not need root_name/
// wsDir resolution at all, so folding it into this function would not
// remove any duplication, only add an unused code path.

import (
	"context"
	"fmt"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// resolveAnalyzeOptions resolves root_name → root= → wsDir fallback,
// inherits a registered DomainRoot's Language by canonicalized path when
// the caller omits it, validates mode, applies confineRoot, and computes
// IgnorePatterns. httpStatus == 0 means success; otherwise errMsg is the
// caller-facing message for that status (never a raw internal error —
// status is one of 400/404/500 depending on which check failed; every
// caller shares this single mapping instead of maintaining its own
// error-to-status logic, which would just reintroduce per-handler
// divergence one layer up).
func resolveAnalyzeOptions(
	ctx context.Context,
	wsRepo wsdomain.WorkspaceRepository,
	rootSvc *dmapp.DomainRootService,
	analyzeBase string,
	workspaceID, rawRoot, rootName, rawLanguage, rawMode string,
) (opts domainmap.ExtractOptions, httpStatus int, errMsg string) {
	root := rawRoot
	language := rawLanguage

	// root_name is a more specific request than "use the workspace's single
	// directory" — resolved before the wsDir fallback below. Its own
	// registered Language is authoritative for THIS name and must never be
	// overridden by the path-based lookup further down: dm_domain_roots is
	// keyed by (workspace_id, name), so the SAME physical path can be
	// registered under several names with DIFFERENT languages (e.g. a
	// monorepo dir registered once as "api-go" and once as "api-ts") — a
	// path lookup would nondeterministically pick whichever OTHER name
	// happens to be returned first (achado #1, code review of this card).
	resolvedViaRootName := false
	if root == "" && rootName != "" {
		if rootSvc == nil {
			// A genuine service-wiring fault (registry unavailable), not a
			// client input error — must be 500, matching handleRootsAdd/
			// -list/-remove's identical rootSvc==nil check (domainmap_roots.go),
			// which already treat this as StatusInternalServerError
			// (CD-DOMAINMAP-ROOTS-HARDENING achado #1: this was the one caller
			// left returning 400 for the same condition).
			return domainmap.ExtractOptions{}, http.StatusInternalServerError, "root_name resolution is unavailable"
		}
		resolvedPath, resolvedLang, err := rootSvc.ResolveRootName(ctx, workspaceID, rootName)
		if err != nil {
			// Status is derived from the sentinel error (domainErr never
			// leaks err's text); the message itself must not embed err's
			// raw text either — it can wrap a repo-layer failure (OWASP A09).
			status := domainErr(err)
			msg := fmt.Sprintf("root_name %q not found", rootName)
			if status != http.StatusNotFound {
				msg = "root_name resolution failed"
			}
			return domainmap.ExtractOptions{}, status, msg
		}
		root = resolvedPath
		if language == "" {
			language = resolvedLang
		}
		resolvedViaRootName = true
	}

	// Resolve root from the workspace directory when still not provided.
	// Always look up the workspace (when available) so its Directory can
	// serve as a fallback confinement base below (CD-957).
	var wsDir string
	if wsRepo != nil && workspaceID != "" {
		ws, wsErr := wsRepo.FindByID(ctx, workspaceID)
		if wsErr == nil && ws != nil {
			wsDir = ws.Directory
		}
		if root == "" {
			if wsDir == "" {
				return domainmap.ExtractOptions{}, 400, "workspace not found and root not provided"
			}
			root = wsDir
		}
	}
	if root == "" {
		return domainmap.ExtractOptions{}, 400, "root is required (or register workspace with a directory)"
	}

	// Confine root to the operator-configured base BEFORE the registry
	// Language lookup below — the lookup must compare against the SAME
	// canonical form used for ComputeScopeKey's Root, or two spellings of
	// the identical physical directory (relative, trailing slash, symlink)
	// diverge on Language and therefore on ComputeScopeKey (achado #2, code
	// review of this card). When workspace_id is provided, also accept
	// paths within the registered workspace's directory — handles
	// multi-workspace setups where analyzeBase is the UKAR project root but
	// the request targets a different workspace (CD-957). This is the fix
	// for the confineRoot bypass in handleEntityEnrich — every caller now
	// goes through this, no exceptions.
	cleanRoot, err := confineRoot(analyzeBase, root)
	if err != nil && wsDir != "" {
		cleanRoot, err = confineRoot(wsDir, root)
	}
	if err != nil {
		return domainmap.ExtractOptions{}, 400, "invalid or out-of-base analyze root"
	}

	// Language convention (epic-wide): a registered DomainRoot's Language is
	// part of that root's identity, not just display metadata. root_name's
	// OWN Language (resolved above) always wins for that name; otherwise a
	// raw root= that canonicalizes to a registered Path, or the wsDir
	// default, inherit the registered Language — so the SAME physical
	// directory always computes the SAME ComputeScopeKey regardless of how
	// it was reached. An explicit language always wins. A path matching no
	// registered DomainRoot keeps Language="". Matching MORE than one
	// registered DomainRoot with DIFFERING languages is ALSO left as
	// Language="" — NOT an error: Language="" is the documented "extract
	// all languages, no filter" default (see domainmap.analyze's MCP
	// description), a valid and deliberate outcome, not a guess. Failing
	// this loud (round-3 review's 409) would have blocked exactly the
	// polyglot-monorepo use case EP-DOMAINMAP-MULTI-ROOT exists to support
	// — a bare `{workspace_id}` request against a dir registered as both
	// ("api-go", go) and ("api-ts", typescript) has no ambiguity to resolve
	// in the first place, since the caller asked for no language filter
	// (round-4 review Major #2 — this fixes a real regression introduced by
	// round-3's over-broad analogy to the ListRoots-failure case below,
	// which IS a genuine infra fault with no valid fallback).
	if language == "" && !resolvedViaRootName && rootSvc != nil {
		resolvedLang, found, lerr := resolveLanguageByCanonicalPath(ctx, rootSvc, workspaceID, cleanRoot)
		if lerr != nil {
			// Fail loud (CLAUDE.md guardrail): a transient registry failure
			// must not silently fall through to Language="", which would
			// compute a DIFFERENT ComputeScopeKey than the same request gets
			// when the registry is healthy — a phantom scope behind a 200
			// (round-2 review Critical #2). Unlike the ambiguous-match case
			// above, there is no valid fallback here: we genuinely don't
			// know whether a match exists.
			return domainmap.ExtractOptions{}, 500, "domain root registry lookup failed"
		}
		if found {
			language = resolvedLang
		}
	}

	mode := domainmap.ExtractMode(rawMode)
	if mode == "" {
		mode = domainmap.ExtractModeSyntax
	}
	if !domainmap.IsValidExtractMode(mode) {
		return domainmap.ExtractOptions{}, 400, "invalid mode: " + string(mode)
	}

	return domainmap.ExtractOptions{
		Root:           cleanRoot,
		Mode:           mode,
		WorkspaceID:    workspaceID,
		Language:       language,
		IgnorePatterns: readDomainAndRagIgnore(cleanRoot),
	}, 0, ""
}

// resolveLanguageByCanonicalPath finds the Language of the registered
// DomainRoot whose Path canonicalizes to the SAME physical directory as
// cleanRoot (confineRoot's canonical output). It runs here in the infra
// layer (not dmapp) so it can canonicalize both sides via canonicalDir —
// dmapp cannot import infra, so its own ResolveLanguageForPath is
// Clean-only and cannot resolve symlinks (removed; this superseded it,
// round-2 review finding #8).
//
// A ListRoots failure PROPAGATES as an error rather than degrading to
// Language="" — silently doing the latter would compute a DIFFERENT
// ComputeScopeKey than the same request gets when the registry is healthy
// (fail-loud guardrail, round-2 review Critical #2). A single registered
// Path that no longer resolves on disk is skipped instead (a stale entry,
// not a systemic failure). If more than one registered root canonicalizes
// to cleanRoot with DIFFERING languages, the match is ambiguous — this
// returns (language="", found=false), deterministically (order-independent:
// ANY conflicting pair short-circuits), NOT an error: Language="" is a
// valid, documented outcome ("extract all languages"), not a guess (see
// resolveAnalyzeOptions's comment above — round-4 review Major #2 reverted
// round-3's 409 here, which broke the polyglot-monorepo use case this whole
// epic exists to support). The caller can still disambiguate via root_name
// or an explicit language when a SPECIFIC single language is wanted
// (round-2 review Major #3, the residual of achado #1: a raw root=/wsDir
// default can't know WHICH registered name was intended).
func resolveLanguageByCanonicalPath(ctx context.Context, rootSvc *dmapp.DomainRootService, workspaceID, cleanRoot string) (language string, found bool, err error) {
	roots, err := rootSvc.ListRoots(ctx, workspaceID)
	if err != nil {
		return "", false, fmt.Errorf("resolve language for path: %w", err)
	}
	for _, r := range roots {
		canon, cerr := canonicalDir(r.Path)
		if cerr != nil {
			continue
		}
		if canon != cleanRoot {
			continue
		}
		if found && r.Language != language {
			return "", false, nil
		}
		language = r.Language
		found = true
	}
	return language, found, nil
}
