// Package dmapp implements the AnalyzeService application use case for the
// domainmap bounded context. It orchestrates extraction, workspace-ID
// normalisation, and atomic persistence via domain ports only.
//
// Layering rule (DIP): this package imports only internal/domain/*. It MUST
// NOT import internal/infra or any concrete adapter.
package dmapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// entityContentHash fingerprints the content that determines an entity's
// embedding (kind + fqn, matching the embed text). Persistence uses it to skip
// re-embedding entities whose content is unchanged across re-analyze (EP-118 W3).
func entityContentHash(e domainmap.CodeEntity) string {
	sum := sha256.Sum256([]byte(string(e.Kind) + "|" + e.FQN))
	return hex.EncodeToString(sum[:])
}

const defaultSnapshotLimit = 5000

// AnalyzeService orchestrates the domain-map analysis pipeline:
//
//  1. Extract code entities and relations via Extractor.
//  2. Normalise WorkspaceID; deduplicate by FQN / (from,to,kind).
//  3. Check context cancellation before entering the persist phase.
//  4. Persist all writes atomically via UnitOfWork (entities + relations + snapshot + scope).
//
// Embedding is DECOUPLED from analyze (EP-118 W1): entities persist with an
// empty EmbeddingID and are embedded later, in batch, by EmbeddingWorker —
// AnalyzeService itself has no embedder/vectorStore dependency.
type AnalyzeService struct {
	extractor domainmap.Extractor
	uow       domainmap.UnitOfWork
	clock     domainmap.Clock

	snapshotLimit int

	roleTagger domainmap.SecRoleTagger // optional, with roleStore (CD-DOMAINMAP-SECURITY-ROLES)
	roleStore  domainmap.EntityRoleStore

	tagScanner   domainmap.OntologyTagScanner // optional AST tag scanner (CD-ONTO-07)
	ontologySink OntologyEnrichmentSink       // optional ontology reconciliation sink (CD-ONTO-07/08)
	deltaQueue   DeltaNotifier                // optional incremental delta indexer queue (CD-ONTO-12)
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Config holds optional tuning parameters for AnalyzeService. Zero values use package defaults.
type Config struct {
	SnapshotLimit int
	Clock         domainmap.Clock
	// RoleTagger and RoleStore add the security role step. Set both or neither.
	RoleTagger domainmap.SecRoleTagger
	RoleStore  domainmap.EntityRoleStore
	// TagScanner and OntologySink enable fail-open ontology extraction and reconciliation.
	TagScanner   domainmap.OntologyTagScanner
	OntologySink OntologyEnrichmentSink
	// DeltaQueue receives changed file events after Persist for incremental RAG indexing.
	DeltaQueue DeltaNotifier
}

// NewAnalyzeService constructs an AnalyzeService. All arguments are required.
func NewAnalyzeService(
	ex domainmap.Extractor,
	uow domainmap.UnitOfWork,
	cfg Config,
) *AnalyzeService {
	limit := cfg.SnapshotLimit
	if limit <= 0 {
		limit = defaultSnapshotLimit
	}
	clock := cfg.Clock
	if clock == nil {
		clock = realClock{}
	}
	return &AnalyzeService{
		extractor:     ex,
		uow:           uow,
		clock:         clock,
		snapshotLimit: limit,
		roleTagger:    cfg.RoleTagger,
		roleStore:     cfg.RoleStore,
		tagScanner:    cfg.TagScanner,
		ontologySink:  cfg.OntologySink,
		deltaQueue:    cfg.DeltaQueue,
	}
}

// Analyze runs the full analysis pipeline for the workspace described by opts.
func (s *AnalyzeService) Analyze(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	if opts.Mode == "" {
		opts.Mode = domainmap.ExtractModeSyntax
	}
	result, err := s.extractor.Extract(ctx, opts)
	if err != nil {
		return domainmap.Snapshot{}, fmt.Errorf("analyze: extract: %w", err)
	}

	// Normalise workspace + dedup. Counts must be exact for the snapshot.
	entities := deduplicateEntities(result.Entities, opts.WorkspaceID)
	relations := deduplicateRelations(result.Relations, opts.WorkspaceID)
	LogCallTargets(slog.Default(), opts, SummarizeCallTargets(entities, relations))

	// EP-118 W3: fingerprint the embed-relevant content so persistence preserves
	// the existing embedding for unchanged entities (no re-embed on re-analyze).
	for i := range entities {
		entities[i].ContentHash = entityContentHash(entities[i])
	}

	// EP-118 W1: embedding is DECOUPLED from analyze. The structural graph
	// (entities + relations, tree-sitter only) persists synchronously here — fast,
	// no Ollama on the critical path. Entities are left with an empty EmbeddingID
	// (= pending) and embedded later, in batch, by the background fleet worker
	// (EmbedPending). rag-search over code is thus eventually consistent; all
	// structural navigation (where-is/query/impact/implementors) is immediate.
	if err := ctx.Err(); err != nil {
		return domainmap.Snapshot{}, fmt.Errorf("analyze: cancelled before persist: %w", err)
	}

	snap := s.buildSnapshot(opts.WorkspaceID, len(entities), len(relations))
	scope := domainmap.ScopeState{
		WorkspaceID: opts.WorkspaceID,
		// EP-DOMAINMAP-MULTI-ROOT: without ScopeKey, every Analyze call for a
		// workspace collapses into the single legacy scope_key='' row, so a
		// second root/language/mode combination's prune sees the FIRST one's
		// files as "stale" and deletes them (the bug this epic exists to fix).
		ScopeKey: domainmap.ComputeScopeKey(opts.Root, opts.Language, opts.Mode),
		LastMode: opts.Mode,
		FileList: collectEntityFiles(entities),
	}
	if err := s.uow.Persist(ctx, entities, relations, snap, scope); err != nil {
		return domainmap.Snapshot{}, fmt.Errorf("analyze: persist: %w", err)
	}
	roles, err := s.persistRoles(ctx, opts, scope.ScopeKey, entities)
	if err != nil {
		return domainmap.Snapshot{}, err
	}
	s.enrichOntology(ctx, opts, entities, relations, roles)
	if s.deltaQueue != nil {
		now := s.clock.Now()
		for _, f := range scope.FileList {
			s.deltaQueue.Enqueue(DeltaEvent{
				WorkspaceID: opts.WorkspaceID,
				Kind:        DeltaChangeFile,
				Key:         f,
				At:          now,
			})
		}
	}

	return snap, nil
}

// ---------------------------------------------------------------------------
// Deduplication helpers
// ---------------------------------------------------------------------------

func deduplicateEntities(raw []domainmap.CodeEntity, workspaceID string) []domainmap.CodeEntity {
	seen := make(map[string]int, len(raw))
	out := make([]domainmap.CodeEntity, 0, len(raw))
	for _, e := range raw {
		e.WorkspaceID = workspaceID
		if idx, ok := seen[e.FQN]; ok {
			out[idx] = e // keep last occurrence
		} else {
			seen[e.FQN] = len(out)
			out = append(out, e)
		}
	}
	return out
}

type relKey struct {
	from, to string
	kind     domainmap.RelationKind
}

func deduplicateRelations(raw []domainmap.Relation, workspaceID string) []domainmap.Relation {
	seen := make(map[relKey]int, len(raw))
	out := make([]domainmap.Relation, 0, len(raw))
	for _, r := range raw {
		r.WorkspaceID = workspaceID
		k := relKey{r.From, r.To, r.Kind}
		if idx, ok := seen[k]; ok {
			out[idx] = r // keep last occurrence
		} else {
			seen[k] = len(out)
			out = append(out, r)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Pipeline helpers
// ---------------------------------------------------------------------------

func (s *AnalyzeService) buildSnapshot(workspaceID string, entityCount, relationCount int) domainmap.Snapshot {
	countOnly := entityCount > s.snapshotLimit || relationCount > s.snapshotLimit
	return domainmap.Snapshot{
		ID:            uuid.New().String(),
		WorkspaceID:   workspaceID,
		EntityCount:   entityCount,
		RelationCount: relationCount,
		CountOnly:     countOnly,
		CreatedAt:     s.clock.Now(),
	}
}

func embeddingID(workspaceID, fqn string) string {
	return "emb:" + workspaceID + ":" + fqn
}

// collectEntityFiles returns the unique File values across entities.
// Used to populate ScopeState.FileList so pg_unit_of_work can prune stale entities.
func collectEntityFiles(entities []domainmap.CodeEntity) []string {
	seen := make(map[string]struct{}, len(entities))
	out := make([]string, 0, len(entities))
	for _, e := range entities {
		if e.File == "" {
			continue
		}
		if _, ok := seen[e.File]; !ok {
			seen[e.File] = struct{}{}
			out = append(out, e.File)
		}
	}
	return out
}
