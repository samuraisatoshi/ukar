// Package domainmap defines the domain model for the domainmap bounded context.
// It maps code symbols (entities) and their relationships within a workspace,
// supporting conformance checking, federated queries, and graph-based views.
//
// Layering rule: this package is stdlib-only and MUST NOT import internal/infra
// or internal/app. Ports (interfaces) are declared here; implementations live
// in the infra/app layers and are wired at the composition root.
package domainmap

import "errors"

// Sentinel errors returned or wrapped by constructors and domain operations.
// Callers should use errors.Is for comparison.
var (
	// ErrNotFound is returned when a requested entity, relation, or record does
	// not exist in the store.
	ErrNotFound = errors.New("domainmap: not found")

	// ErrDuplicateFQN is returned when an attempt is made to persist a
	// CodeEntity whose FQN already exists for the given workspace.
	ErrDuplicateFQN = errors.New("domainmap: duplicate FQN")

	// ErrTypeCheckRequired is returned when an operation requires the
	// type-check extraction mode but a syntax-only snapshot was used.
	ErrTypeCheckRequired = errors.New("domainmap: type-check extraction required for this operation")

	// ErrSnapshotTooLarge is returned when a Snapshot's entity/relation counts
	// exceed the configured workspace limit.
	ErrSnapshotTooLarge = errors.New("domainmap: snapshot exceeds workspace size limit")

	// ErrFederateNotSupported is returned when a federated query is requested
	// for a workspace or language that has no registered extractor delegate.
	ErrFederateNotSupported = errors.New("domainmap: federate not supported for this workspace or language")

	// ErrUnsupportedLanguage is returned when an analysis names a language that has no extractor.
	ErrUnsupportedLanguage = errors.New("domainmap: unsupported language")

	// ErrEmptyFQN is returned by NewCodeEntity when the supplied FQN is empty.
	ErrEmptyFQN = errors.New("domainmap: FQN must not be empty")

	// ErrInvalidRelationKind is returned by NewRelation when the supplied
	// RelationKind is not one of the recognised constant values.
	ErrInvalidRelationKind = errors.New("domainmap: invalid relation kind")

	// ErrReindexRateLimited is returned by RAGIndexService.IndexAll when a full
	// reindex was requested within the 1-hour cooldown window for the workspace.
	ErrReindexRateLimited = errors.New("REINDEX_RATE_LIMITED")

	// ErrEmptyQuery is returned by SanitizeRAGQuery when the query is blank.
	ErrEmptyQuery = errors.New("domainmap: query must not be empty")

	// ErrQueryInjection is returned by SanitizeRAGQuery when a known prompt
	// injection pattern is detected (e.g. "ignore previous", "system:").
	ErrQueryInjection = errors.New("QUERY_INJECTION_PATTERN")

	// ErrEmptyRootName is returned by NewDomainRoot when name is empty.
	ErrEmptyRootName = errors.New("domainmap: domain root name must not be empty")

	// ErrInvalidRootName is returned by NewDomainRoot when name is too long,
	// contains a character outside [A-Za-z0-9._-], or contains ".." — names
	// are identifiers, not paths, and must not be usable to escape their
	// (workspace_id, name) storage key. This message is echoed verbatim to
	// MCP callers (domainmap.roots-add), so keep it accurate to the actual
	// validation rule, not just its historical deny-list precursor.
	ErrInvalidRootName = errors.New("domainmap: domain root name must match [A-Za-z0-9._-], be at most 128 bytes, and not contain '..'")

	// ErrEmptyRootPath is returned by NewDomainRoot when path is empty.
	ErrEmptyRootPath = errors.New("domainmap: domain root path must not be empty")

	// ErrRelativeRootPath is returned by NewDomainRoot when path is not
	// absolute. A relative Path would resolve via filepath.Abs against the
	// ukar-core daemon's OWN working directory at analyze time, not against
	// any caller-meaningful location — whether it then matches a request's
	// canonicalized root depends on where the daemon happened to start
	// (round-2 review of CD-DOMAINMAP-ANALYZE-CALLER-PARITY, Minor #10).
	ErrRelativeRootPath = errors.New("domainmap: domain root path must be absolute")

	// ErrOverlappingRootPath is returned by DomainRootService.AddRoot when
	// path is a strict ancestor or descendant of an already-registered
	// DomainRoot's path in the same workspace. dm_entities has no scope_key
	// column, so two nested roots analyzing the same file would prune each
	// other's rows (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS, resíduo 1).
	ErrOverlappingRootPath = errors.New("domainmap: domain root path overlaps with an already-registered root")
)
