package dmapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// ScoredEntity pairs a CodeEntity with its semantic similarity score returned
// by a vector search. Higher Score values indicate closer proximity to the query.
type ScoredEntity struct {
	Entity domainmap.CodeEntity
	Score  float32
}

// QueryService implements the read-side use cases for the domainmap bounded
// context. It composes reader and querier ports to serve four operations:
// List, WhereIs, SemanticSearch, and Implementors.
//
// Layering: imports domain ports only — internal/infra is never imported (DIP).
type QueryService struct {
	entityReader    domainmap.EntityReader
	entityQuerier   domainmap.EntityQuerier
	relationReader  domainmap.RelationReader
	relationQuerier domainmap.RelationQuerier
	vectorStore     vector.VectorStore
	embedder        inference.Embedder
}

// NewQueryService constructs a QueryService. All port dependencies are
// required; passing nil causes a nil-pointer dereference at first use
// (fail-fast, no silent masking).
func NewQueryService(
	er domainmap.EntityReader,
	eq domainmap.EntityQuerier,
	rr domainmap.RelationReader,
	rq domainmap.RelationQuerier,
	vs vector.VectorStore,
	emb inference.Embedder,
) *QueryService {
	return &QueryService{
		entityReader:    er,
		entityQuerier:   eq,
		relationReader:  rr,
		relationQuerier: rq,
		vectorStore:     vs,
		embedder:        emb,
	}
}

// ---------------------------------------------------------------------------
// List
// ---------------------------------------------------------------------------

// List returns all CodeEntity records in the workspace, delegating directly to
// EntityReader.List.
func (q *QueryService) List(ctx context.Context, workspaceID string) ([]domainmap.CodeEntity, error) {
	entities, err := q.entityReader.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("query: list ws=%q: %w", workspaceID, err)
	}
	return entities, nil
}

// ---------------------------------------------------------------------------
// WhereIs
// ---------------------------------------------------------------------------

// WhereIs retrieves the CodeEntity identified by (fqn, workspaceID), including
// its Package, File, and Line location fields. Returns domainmap.ErrNotFound
// when the FQN does not exist in the workspace.
func (q *QueryService) WhereIs(ctx context.Context, workspaceID, fqn string) (domainmap.CodeEntity, error) {
	entity, err := q.entityReader.Get(ctx, fqn, workspaceID)
	if errors.Is(err, domainmap.ErrNotFound) {
		return domainmap.CodeEntity{}, domainmap.ErrNotFound
	}
	if err != nil {
		return domainmap.CodeEntity{}, fmt.Errorf("query: where-is fqn=%q: %w", fqn, err)
	}
	return entity, nil
}

// ---------------------------------------------------------------------------
// SemanticSearch
// ---------------------------------------------------------------------------

// SemanticSearch finds the k most semantically similar entities to query
// within the workspace.
//
// Pipeline:
//  1. Embed the query text via Embedder.
//  2. Search the vector store for top-k neighbours.
//  3. Filter hits: drop any match whose "workspace" metadata != workspaceID
//     (prevents cross-workspace contamination when workspaces share a store).
//  4. Hydrate: read "fqn" metadata → EntityReader.Get to load the full entity.
//     Hits with a missing/empty "fqn" key or a stale embedding (entity deleted
//     since last extraction) are silently skipped.
//
// Returns an error for an empty query or k ≤ 0 before touching any port.
func (q *QueryService) SemanticSearch(ctx context.Context, workspaceID, query string, k int) ([]ScoredEntity, error) {
	if query == "" {
		return nil, fmt.Errorf("query: semantic_search: empty query text")
	}
	if k <= 0 {
		return nil, fmt.Errorf("query: semantic_search: k must be > 0, got %d", k)
	}

	vec, err := q.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query: semantic_search embed: %w", err)
	}

	// Workspace and namespace are SQL predicates before the top-k limit: the k hits are this
	// tenant's code vectors, never its vault/kb/tip ones (12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md).
	matches, err := q.vectorStore.SearchInWorkspace(ctx, workspaceID, domainmap.EntityVectorNamespace, vec, k)
	if err != nil {
		return nil, fmt.Errorf("query: semantic_search vector: %w", err)
	}

	results := make([]ScoredEntity, 0, len(matches))
	for _, m := range matches {
		fqn := m.Metadata["fqn"]
		if fqn == "" {
			continue
		}
		entity, err := q.entityReader.Get(ctx, fqn, workspaceID)
		if errors.Is(err, domainmap.ErrNotFound) {
			// Stale embedding: entity was removed after the last extraction.
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("query: semantic_search hydrate fqn=%q: %w", fqn, err)
		}
		results = append(results, ScoredEntity{Entity: entity, Score: m.Score})
	}
	return results, nil
}

// ---------------------------------------------------------------------------
// Implementors
// ---------------------------------------------------------------------------

// Implementors returns all entities in the workspace that implement
// interfaceFQN, trusting only STORED "implements" relation edges whose
// Metadata[domainmap.MetadataKeyVerifiedBy] == domainmap.VerifiedByTypeCheck
// — i.e. edges a real type-checker verified (internal/infra/extractor/
// typecheck_pass.go's types.Implements() check), not any extractor's
// syntax-only guess (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS, resíduo 2).
//
// This is NOT gated on Relation.Confidence — round-2 review found that an
// earlier version of this fix used Confidence>=1.0 as the trust signal, but
// Confidence measures PARSE certainty, not semantic verification:
// ConfidenceExtracted (1.0) is what tree-sitter extractors ALSO emit for a
// purely textual "implements X" clause with no type-checker ever confirming
// the class actually satisfies the interface (round-2 review Critical — the
// Confidence-based fix flipped the original false-negative into a
// false-positive, which is strictly worse: a client would treat unverified
// data as type-checker-trustworthy). Metadata carries a provenance signal
// Confidence cannot: only typecheck_pass.go's genuinely-verified edges set
// it, so no extractor can accidentally satisfy this gate via mere parsing.
//
// This is also a per-edge check, not a per-scope one: an even earlier
// version (round-1 review) trusted or withheld the WHOLE workspace based on
// every ScopeState's Language/Mode — but Language="" is the documented
// "extract all languages" default (resolveAnalyzeOptions, and the common
// case for any workspace with no DomainRoot registered), so that gate
// rejected the single most common analyze shape, making Implementors
// permanently unusable for it. The per-edge Metadata check sidesteps the
// whole problem: it doesn't need to know which scope or language produced
// an edge, and it works correctly in a polyglot workspace — a Go-verified
// edge is trusted even if another scope in the SAME workspace is
// syntax-only or a different, non-type-checked language.
//
// ErrTypeCheckRequired is returned when no edge is marked verified — the
// workspace has no type-check-verified "implements" data for interfaceFQN
// yet (never analysed, analysed only in syntax mode, or has no Go code).
//
// Stale relation edges (whose From FQN no longer exists in dm_entities) are
// silently skipped.
func (q *QueryService) Implementors(ctx context.Context, workspaceID, interfaceFQN string) ([]domainmap.CodeEntity, error) {
	relations, err := q.relationReader.List(ctx, workspaceID)
	if err != nil {
		// A genuine repo/DB error must surface as such — never mask it behind
		// ErrTypeCheckRequired, which the caller would (mis)read as "just
		// re-run analyze with type_check", hiding an actual outage.
		return nil, fmt.Errorf("query: implementors list relations ws=%q: %w", workspaceID, err)
	}

	entities := make([]domainmap.CodeEntity, 0)
	trusted := false
	for _, rel := range relations {
		if rel.Kind != domainmap.RelationKindImplements || rel.To != interfaceFQN {
			continue
		}
		if rel.Metadata[domainmap.MetadataKeyVerifiedBy] != domainmap.VerifiedByTypeCheck {
			continue // syntax-only guess, not type-checker-verified
		}
		trusted = true
		entity, err := q.entityReader.Get(ctx, rel.From, workspaceID)
		if errors.Is(err, domainmap.ErrNotFound) {
			continue // stale edge
		}
		if err != nil {
			return nil, fmt.Errorf("query: implementors hydrate from=%q: %w", rel.From, err)
		}
		entities = append(entities, entity)
	}
	if !trusted {
		return nil, fmt.Errorf("query: implementors %q: %w — reanalyze only the root containing this interface and its implementations with mode=\"type_check\" (other roots/languages in the same workspace are unaffected)", interfaceFQN, domainmap.ErrTypeCheckRequired)
	}
	return entities, nil
}
