package domainmap

import "path/filepath"

// ExtractMode selects the analysis depth for a code-extraction run.
// Deeper modes produce more accurate results but require a fully compilable
// codebase and take longer to complete.
type ExtractMode string

const (
	// ExtractModeSyntax performs AST-level (syntax-only) analysis. This is the
	// default mode. It is fast and does not require the code to type-check
	// cleanly, making it suitable for partial or in-progress codebases.
	ExtractModeSyntax ExtractMode = "syntax"

	// ExtractModeTypeCheck performs full type-check analysis. It is slower than
	// syntax mode but produces higher-fidelity relation data (e.g. accurate
	// interface-implementation edges and call-graph resolution). Requires the
	// source tree to compile without errors.
	ExtractModeTypeCheck ExtractMode = "type_check"
)

// IsValidExtractMode reports whether m is one of the recognised ExtractMode
// constants. Used at the HTTP boundary (e.g. domainmap.analyze-all's modes
// array) to reject a typo'd mode with a clear error instead of letting it
// flow into ComputeScopeKey and silently mint a phantom scope_key that no
// legitimate re-analyze will ever match again.
func IsValidExtractMode(m ExtractMode) bool {
	switch m {
	case ExtractModeSyntax, ExtractModeTypeCheck:
		return true
	default:
		return false
	}
}

// ExtractOptions configures a single code-extraction run.
type ExtractOptions struct {
	// Mode selects the analysis depth. Defaults to ExtractModeSyntax when
	// left as the zero value.
	Mode ExtractMode

	// Root is the filesystem path of the directory tree to analyse. The
	// extractor walks this tree recursively. Must be a valid directory path;
	// interpretation (relative vs absolute) is left to the Extractor
	// implementation.
	Root string

	// WorkspaceID tags every entity and relation produced by this run with the
	// given workspace scope.
	WorkspaceID string

	// Language is an optional hint that the CompositeExtractor uses to select
	// the appropriate per-language delegate (e.g. "go", "python"). When empty,
	// CompositeExtractor calls all registered delegates and merges their
	// results.
	Language string

	// IgnorePatterns lists glob/prefix patterns of directory or file paths to
	// exclude from extraction. Entries are matched against the path relative to
	// Root using filepath.Match (glob) or prefix matching. Patterns from
	// .domain-and-rag-ignore are passed here at call sites.
	// polySkippedDirs in the walker acts as a hardcoded fallback.
	IgnorePatterns []string
}

// ExtractResult holds the entities and relations discovered during a single
// extraction run. Both slices are ordered by discovery order (typically
// depth-first file walk); callers that need stable ordering must sort
// themselves.
type ExtractResult struct {
	// Entities are the code symbols discovered in the source tree.
	Entities []CodeEntity

	// Relations are the directed edges between discovered code symbols.
	Relations []Relation
}

// ScopeState records the last-known extraction state for one SCOPE within a
// workspace — a scope is one (root, language, mode) combination, identified
// by ScopeKey (see ComputeScopeKey). A workspace with multiple domain roots
// (e.g. a monorepo with backend-go/, frontend-ts/, mobile-kotlin/) has one
// ScopeState per combination that has ever been analysed; each is an
// independent, additive layer — extracting one scope must never affect the
// FileList (and therefore the stale-entity pruning) of another.
type ScopeState struct {
	// WorkspaceID identifies the workspace this state belongs to.
	WorkspaceID string

	// ScopeKey identifies which (root, language, mode) combination this state
	// describes — see ComputeScopeKey. The empty string is a valid key (the
	// legacy, pre-EP-DOMAINMAP-MULTI-ROOT single-scope-per-workspace shape).
	ScopeKey string

	// LastMode is the ExtractMode used in the most recent extraction run of
	// THIS scope (not the workspace as a whole — a workspace may have scopes
	// in different modes simultaneously).
	LastMode ExtractMode

	// FileList holds the relative paths of all files that were processed in
	// the last run of THIS scope. It may be nil if no extraction has been
	// performed yet for this scope, or if the extractor does not track
	// individual files.
	FileList []string
}

// ComputeScopeKey derives the deterministic identifier for a (root, language,
// mode) scan scope. Same inputs (byte-for-byte) always produce the same key;
// any differing input produces a different key. root is normalised via
// filepath.Clean first so "./x" and "x" do not accidentally diverge. language
// == "" is a valid key component (CompositeExtractor merging all languages in
// one run), not a special case.
func ComputeScopeKey(root, language string, mode ExtractMode) string {
	if root != "" {
		root = filepath.Clean(root)
	}
	return root + "|" + language + "|" + string(mode)
}
