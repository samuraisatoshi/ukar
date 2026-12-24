package domainmap

import (
	"context"
	"time"
)

// Clock is the port through which the application layer supplies wall-clock
// time. The domain never reads the system clock directly; adapters inject a
// real clock at the composition root (and a fixed clock in tests). Mirrors
// kanban.Clock / iac.Clock / deploy.Clock.
type Clock interface {
	// Now returns the current time.
	Now() time.Time
}

// ---------------------------------------------------------------------------
// Extraction ports
// ---------------------------------------------------------------------------

// FileExtractor parses a single source file and returns the entities and
// relations it contains. It operates below the Extractor level — per file,
// not per directory tree — following the graphify two-pass pattern:
//
//  1. Definitions walk: extract nodes (functions, types, imports) as EXTRACTED edges.
//  2. Call-graph walk: resolve call/uses edges as INFERRED edges.
//
// FileExtractor implementations live in internal/infra/extractor and are
// composed into a directory-level Extractor by an adapter. They must be safe
// for concurrent use across goroutines; each call operates on independent state.
type FileExtractor interface {
	// ExtractFile parses source (the raw bytes of path) and returns the
	// discovered entities and relations. WorkspaceID is set on every returned
	// entity and relation. External/stdlib targets that cannot be resolved to
	// a known entity are silently dropped. Isolated (degree-zero code) nodes
	// are also excluded from the result.
	ExtractFile(path string, source []byte, workspaceID string) (ExtractResult, error)
}

// Extractor analyses source code rooted at ExtractOptions.Root and returns the
// entities and relations it discovers. Each language or analysis backend
// provides its own implementation in internal/infra; the domain depends only on
// this abstraction (Dependency Inversion Principle).
type Extractor interface {
	// Extract performs a code-analysis run with the given options and returns
	// the discovered entities and relations. It must propagate context
	// cancellation and return a non-nil error on failure.
	Extract(ctx context.Context, opts ExtractOptions) (ExtractResult, error)
}

// ---------------------------------------------------------------------------
// Entity repository ports (Interface Segregation Principle)
// ---------------------------------------------------------------------------

// EntityReader provides read access to persisted CodeEntity records.
// Implementations must be safe for concurrent use.
type EntityReader interface {
	// Get retrieves the CodeEntity identified by (fqn, workspaceID).
	// Returns ErrNotFound when no matching record exists.
	Get(ctx context.Context, fqn, workspaceID string) (CodeEntity, error)

	// List returns all CodeEntity records for the given workspace, in
	// implementation-defined order. Returns an empty slice (not an error) when
	// the workspace has no entities.
	List(ctx context.Context, workspaceID string) ([]CodeEntity, error)

	// ListByFile returns all CodeEntity records declared in file within
	// workspaceID, ordered by line (CD-DOMAINMAP-ENDLINE) — the fast path for
	// resolving a symbol's precise span without a live LSP round-trip. Returns
	// an empty slice (not an error) when the file has no entities.
	ListByFile(ctx context.Context, workspaceID, file string) ([]CodeEntity, error)
}

// EntityWriter manages persistence mutations for CodeEntity records.
type EntityWriter interface {
	// Save inserts or replaces the entity. Implementations should return
	// ErrDuplicateFQN when a uniqueness constraint is violated and
	// upsert-on-conflict is not the intended behaviour.
	Save(ctx context.Context, e CodeEntity) error

	// Delete removes the entity identified by (fqn, workspaceID).
	// It is not an error to delete a non-existent entity.
	Delete(ctx context.Context, fqn, workspaceID string) error

	// DeleteAll removes every entity that belongs to workspaceID. Used during
	// workspace reset or re-extraction.
	DeleteAll(ctx context.Context, workspaceID string) error
}

// EntityQuerier runs structured graph queries over CodeEntity records.
// The query language is implementation-defined (e.g. a DSL or Cypher subset).
type EntityQuerier interface {
	// Query executes query against the entity graph for workspaceID and returns
	// the matching entities. Returns an empty slice (not an error) when no
	// entities match.
	Query(ctx context.Context, workspaceID, query string) ([]CodeEntity, error)
}

// ---------------------------------------------------------------------------
// Relation repository ports (Interface Segregation Principle)
// ---------------------------------------------------------------------------

// RelationReader provides read access to persisted Relation records.
type RelationReader interface {
	// Get retrieves the Relation identified by (from, to, kind).
	// Returns ErrNotFound when no matching record exists.
	Get(ctx context.Context, from, to string, kind RelationKind) (Relation, error)

	// List returns all Relation records for the given workspace.
	List(ctx context.Context, workspaceID string) ([]Relation, error)
}

// RelationWriter manages persistence mutations for Relation records.
type RelationWriter interface {
	// Save inserts or replaces the relation.
	Save(ctx context.Context, r Relation) error

	// Delete removes the relation identified by (from, to, kind).
	Delete(ctx context.Context, from, to string, kind RelationKind) error

	// DeleteAll removes every relation that belongs to workspaceID.
	DeleteAll(ctx context.Context, workspaceID string) error
}

// RelationQuerier runs structured graph queries over Relation records.
type RelationQuerier interface {
	// Query executes query against the relation graph for workspaceID and
	// returns the matching relations.
	Query(ctx context.Context, workspaceID, query string) ([]Relation, error)
}

// ---------------------------------------------------------------------------
// Supporting repository ports
// ---------------------------------------------------------------------------

// ContractRepo manages Contract persistence. It combines read and write
// operations because contracts are typically managed together (CRUD).
type ContractRepo interface {
	// Get retrieves the Contract identified by (id, workspaceID).
	Get(ctx context.Context, id, workspaceID string) (Contract, error)

	// List returns all contracts for the given workspace.
	List(ctx context.Context, workspaceID string) ([]Contract, error)

	// Save inserts or replaces the contract.
	Save(ctx context.Context, c Contract) error

	// Delete removes the contract identified by (id, workspaceID).
	Delete(ctx context.Context, id, workspaceID string) error
}

// SnapshotRepo manages Snapshot persistence.
type SnapshotRepo interface {
	// Get retrieves the Snapshot identified by (id, workspaceID).
	Get(ctx context.Context, id, workspaceID string) (Snapshot, error)

	// List returns all snapshots for the given workspace, ordered by
	// CreatedAt descending (newest first) where possible.
	List(ctx context.Context, workspaceID string) ([]Snapshot, error)

	// Save inserts or replaces the snapshot.
	Save(ctx context.Context, s Snapshot) error

	// Delete removes the snapshot identified by (id, workspaceID).
	Delete(ctx context.Context, id, workspaceID string) error
}

// ViewRepo manages DomainView persistence.
type ViewRepo interface {
	// Get retrieves the DomainView identified by (name, workspaceID).
	Get(ctx context.Context, name, workspaceID string) (DomainView, error)

	// List returns all views registered for the given workspace.
	List(ctx context.Context, workspaceID string) ([]DomainView, error)

	// Save inserts or replaces the view.
	Save(ctx context.Context, v DomainView) error

	// Delete removes the view identified by (name, workspaceID).
	Delete(ctx context.Context, name, workspaceID string) error
}

// ScopeStateRepo manages ScopeState persistence. There is at most one
// ScopeState record per (workspace, scope_key) — a workspace may have many,
// one per (root, language, mode) combination that has ever been analysed
// (see ScopeState, ComputeScopeKey).
type ScopeStateRepo interface {
	// GetAll retrieves every ScopeState persisted for workspaceID (one per
	// scope_key). Returns an empty, non-nil slice — never ErrNotFound — when
	// nothing has been persisted yet; callers that need an "at least one
	// scope analysed" precondition check the returned length themselves.
	GetAll(ctx context.Context, workspaceID string) ([]ScopeState, error)

	// Save inserts or replaces the scope state for (s.WorkspaceID, s.ScopeKey).
	Save(ctx context.Context, s ScopeState) error
}

// DomainRootRepo manages DomainRoot persistence (EP-DOMAINMAP-MULTI-ROOT card
// 4). ISP: kept separate from ScopeStateRepo — a caller resolving a
// root_name has no reason to depend on scope-state persistence, and vice
// versa.
type DomainRootRepo interface {
	// Add inserts or replaces the DomainRoot for (r.WorkspaceID, r.Name).
	Add(ctx context.Context, r DomainRoot) error

	// List retrieves every DomainRoot registered for workspaceID. Returns an
	// empty, non-nil slice — never ErrNotFound — when none are registered.
	List(ctx context.Context, workspaceID string) ([]DomainRoot, error)

	// Remove deletes the DomainRoot named name for workspaceID. Returns
	// ErrNotFound if no such DomainRoot is registered.
	Remove(ctx context.Context, workspaceID, name string) error
}

// UnitOfWork is the transactional persistence boundary for AnalyzeService.
// A single Persist call writes entities, relations, snapshot, and scope state
// atomically — either all succeed or none are durably visible.
type UnitOfWork interface {
	// Persist atomically writes all four data sets. Returns an error on any
	// failure; no partial state must be durable after an error return.
	Persist(ctx context.Context, entities []CodeEntity, relations []Relation, snap Snapshot, scope ScopeState) error
}

// ---------------------------------------------------------------------------
// Graph traversal port (Interface Segregation Principle)
// ---------------------------------------------------------------------------

// RelationGraph provides depth-bounded, cycle-safe graph traversal over the
// directed relation graph for a workspace. It is implemented in the infra layer
// and injected into app services that require graph reachability (e.g.
// ImpactService).
type RelationGraph interface {
	// Descendants returns one edge for each node reachable forward from fqn within maxDepth hops.
	// The seed is never in the result, and each node is expanded once. Empty kinds means all kinds.
	Descendants(ctx context.Context, workspaceID, fqn string, kinds []RelationKind, maxDepth int) ([]Relation, error)

	// Ancestors is the backward walk of Descendants: one edge for each node that reaches fqn, with the same rules.
	Ancestors(ctx context.Context, workspaceID, fqn string, kinds []RelationKind, maxDepth int) ([]Relation, error)
}

// ---------------------------------------------------------------------------
// Conformance port
// ---------------------------------------------------------------------------

// ConformanceChecker evaluates all registered Contracts for a workspace and
// returns one ConformanceResult per rule evaluated. It is implemented in the
// app or infra layer and wired at the composition root.
type ConformanceChecker interface {
	// Check runs all registered contract rules for workspaceID and returns one
	// result per rule. A non-nil error is a systemic failure (the store does not
	// answer). A rule that cannot run gets a result with Error set; violations
	// stay inside ConformanceResult.Violations, not in the error.
	Check(ctx context.Context, workspaceID string) ([]ConformanceResult, error)
}

// ---------------------------------------------------------------------------
// RAG indexing port
// ---------------------------------------------------------------------------

// RAGSearchPort is the secondary port through which the domainmap app layer
// delegates entity indexing into an external RAG/embedding store. The domain
// never depends on ragapp or vector packages directly (DIP). Adapters live in
// internal/infra and are wired at the composition root.
type RAGSearchPort interface {
	// IndexDoc upserts a single document into the RAG store with the given id,
	// textual content, and metadata tags (workspace_id, entity_id, …).
	// Implementations must be safe for concurrent use.
	IndexDoc(ctx context.Context, id, content string, tags map[string]string) error

	// IndexDocsBatch upserts multiple documents, computing their embeddings via
	// batched calls to the embed backend instead of one HTTP round-trip per
	// document. Used by large-workspace reindex (CD-RAG-INDEX-BATCH-TIMEOUT-FIX)
	// to avoid flooding a single-slot local embedding server with thousands of
	// sequential requests. Implementations must be safe for concurrent use.
	IndexDocsBatch(ctx context.Context, docs []RAGIndexDoc) error
}

// RAGIndexDoc is one document to index via RAGSearchPort.IndexDocsBatch.
type RAGIndexDoc struct {
	// ID is the document identifier (the entity FQN for domainmap indexing).
	ID string
	// Content is the indexable text.
	Content string
	// Tags is the metadata attached to the stored embedding.
	Tags map[string]string
}

// DomainMapSearchResult is a single hit returned by a RAG similarity search
// over the domainmap entity corpus. Results are ordered by Score descending.
type DomainMapSearchResult struct {
	// EntityID is the FQN of the matched CodeEntity (from the entity_id tag).
	EntityID string `json:"entity_id"`
	// WorkspaceID is the workspace the entity belongs to.
	WorkspaceID string `json:"workspace_id"`
	// Content is the indexed text of the entity chunk.
	Content string `json:"content"`
	// Score is the similarity score (higher = more relevant).
	Score float32 `json:"score"`
}

// RAGQueryPort is the secondary port for semantic similarity search over the
// indexed domainmap entity corpus. Results are pre-filtered by workspace_id so
// cross-workspace data leakage is impossible at the adapter level (SEC-R03).
type RAGQueryPort interface {
	// QueryByWorkspace searches for the top-k entities matching query within
	// workspaceID. Results must be filtered exclusively to that workspace — the
	// caller cannot override this constraint. Returns an empty slice (not an
	// error) when there are no matches.
	QueryByWorkspace(ctx context.Context, query, workspaceID string, k int) ([]DomainMapSearchResult, error)
}
