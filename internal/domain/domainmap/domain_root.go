package domainmap

import (
	"path/filepath"
	"regexp"
	"strings"
)

// DomainRoot is a named, registered analysis root within a workspace
// (EP-DOMAINMAP-MULTI-ROOT card 4): a monorepo with N language-specific
// folders (backend-go/, frontend-ts/, mobile-kotlin/) registers one
// DomainRoot per folder so `domainmap.analyze` can resolve `root_name`
// instead of requiring the caller to pass a raw path every time.
//
// Name is a stable identifier, distinct from Path: Path may change (a repo
// reorganisation), Name should not — it is the caller-facing handle and the
// natural-key half of persistence (workspace_id, name).
type DomainRoot struct {
	WorkspaceID string
	Name        string
	Path        string
	// Language is an optional hint (e.g. "go", "typescript"). It is NOT
	// required, but it DOES affect ComputeScopeKey indirectly: when a
	// caller omits Language, the HTTP layer (resolveAnalyzeOptions,
	// internal/infra/httpapi/rag) inherits it from the registered
	// DomainRoot whose Path canonicalizes to the SAME physical directory
	// as the resolved Root (EP-DOMAINMAP-MULTI-ROOT cards 4/5,
	// CD-DOMAINMAP-ANALYZE-CALLER-PARITY). This is a deliberate tradeoff,
	// not an oversight: registering or editing a root's Language changes
	// the ComputeScopeKey a FUTURE caller-omitted-language analyze
	// computes against that same physical path — a previously-run
	// analyze's entity/relation rows stay under the OLD scope_key and
	// become unreachable from the new default until re-analyzed. An
	// explicit Language on the request always overrides this
	// inheritance and is unaffected by registry changes.
	Language string
}

// maxRootNameLen bounds Name to a reasonable identifier length (defence
// against pathological storage keys, not a real-world constraint).
const maxRootNameLen = 128

// validRootNameChars matches the allowed charset for Name: letters, digits,
// '.', '_', '-'. Deliberately excludes whitespace, control characters (a NUL
// byte would otherwise reach pgx and fail with an opaque driver error rather
// than a clear domain validation error), and path/traversal separators (the
// allow-list itself rejects '/' and '\'; ".." is checked separately below
// since '.' is otherwise a legitimate character, e.g. "my.service").
var validRootNameChars = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// NewDomainRoot validates and constructs a DomainRoot. Name must be
// non-empty, at most maxRootNameLen bytes, match validRootNameChars, and not
// contain ".." — it is an identifier used as half of a storage key, not a
// path component, so it must not be usable to traverse or collide across
// workspaces. Path must be non-empty and absolute — further path
// confinement (does it resolve inside an allowed base) is an
// infrastructure-layer concern (confineRoot), not a domain invariant, but a
// relative Path has no stable meaning outside the daemon's own working
// directory at analyze time (round-2 review Minor #10).
func NewDomainRoot(workspaceID, name, path, language string) (DomainRoot, error) {
	if name == "" {
		return DomainRoot{}, ErrEmptyRootName
	}
	if len(name) > maxRootNameLen || !validRootNameChars.MatchString(name) || strings.Contains(name, "..") {
		return DomainRoot{}, ErrInvalidRootName
	}
	if path == "" {
		return DomainRoot{}, ErrEmptyRootPath
	}
	if !filepath.IsAbs(path) {
		return DomainRoot{}, ErrRelativeRootPath
	}
	return DomainRoot{
		WorkspaceID: workspaceID,
		Name:        name,
		Path:        path,
		Language:    language,
	}, nil
}

// PathsOverlap reports whether a and b are DIFFERENT paths where one is a
// strict ancestor of the other (e.g. "/repo" and "/repo/backend"). Identical
// paths are NOT an overlap — registering the SAME physical directory under
// two different names/languages is a deliberately supported case
// (CD-DOMAINMAP-ANALYZE-CALLER-PARITY's root_name-authoritative-over-
// duplicate-path tests). Comparison is filepath.Clean-only (domain layer
// cannot resolve symlinks without importing infra — same constraint as
// NewDomainRoot's absolute-path check); a symlink-only overlap is a known,
// narrower residual, not this check's job (CD-DOMAINMAP-SCOPE-OVERLAP-
// RESIDUALS). Two OTHER known, narrower gaps of the same kind: it does not
// canonicalize case (macOS/Windows filesystems are case-insensitive, so
// "/repo" and "/REPO/backend" ARE the same physical nesting but compare as
// unrelated here — round-1 review Minor #4); and a registered Path read
// back from the repo that happens to be relative (bypassing NewDomainRoot's
// own check, e.g. a row written before that validation existed) makes
// filepath.Rel fail, which this function treats as "no overlap" — i.e. it
// fails OPEN, silently, for that one comparison, not fails closed.
//
// Used by DomainRootService.AddRoot to reject the registration that enables
// the concrete cross-scope prune collision: two registered roots whose
// physical directories nest can list the SAME file across two DIFFERENT
// scope_keys, and dm_entities has no scope_key column to disambiguate a
// prune DELETE between them (see uowPruneStaleEntities). AddRoot's List+Add
// is also not transactional — two concurrent roots-add calls for paths that
// would overlap each other (but don't yet exist in the List either call
// observes) can BOTH pass this check (TOCTOU, round-1 review Minor #3).
// This check is the ONLY defence against the destructive prune scenario
// above, so closing the concurrency gap (a transaction or a DB constraint)
// is real follow-up work, not merely theoretical.
func PathsOverlap(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if a == b {
		return false
	}
	return isStrictAncestor(a, b) || isStrictAncestor(b, a)
}

// isStrictAncestor reports whether child is a strict descendant of parent
// (parent != child, and child resolves to a path INSIDE parent).
func isStrictAncestor(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
