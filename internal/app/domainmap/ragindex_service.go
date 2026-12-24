package dmapp

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Index rules: 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decisions).

const reindexCooldown = time.Hour

// ragIndexBatchSize is the number of entities grouped per IndexDocsBatch call.
// Mirrors the embed sub-batch size (CD-RAG-INDEX-BATCH-TIMEOUT-FIX) so progress
// is checkpointed at the same granularity the embed backend is called at.
const ragIndexBatchSize = 128

// RAGIndexReport is what one index run did.
type RAGIndexReport struct {
	// Indexed is the number of entities whose document was written.
	Indexed int
	// SkippedOrphan is the number of entities left out because only a removable orphan
	// layer owns their file; their documents already indexed are removed by the prune.
	SkippedOrphan int
	// DeletedStale is the number of corpus chunks the cleanup removed: chunks of entities
	// that no longer exist plus chunks of an older revision of an indexed entity.
	DeletedStale int
	// MoreStale is true when the cleanup stopped at its per-run cap; run again.
	MoreStale bool
}

// RAGIndexService indexes the CodeEntity records of a workspace into the RAG
// store via the RAGSearchPort port. Rate limited to one full reindex per hour
// per workspace; subsequent calls within the cooldown return ErrReindexRateLimited.
type RAGIndexService struct {
	reader    domainmap.EntityReader
	relReader domainmap.RelationReader
	ragPort   domainmap.RAGSearchPort
	clock     domainmap.Clock
	orphans     domainmap.OrphanFileSource // optional: without it no entity is skipped
	reconcile   domainmap.CorpusReconciler // optional: without it no stale chunk is removed
	richCtx     RichEntityContextProvider  // optional: enriches entity docs with ontology context
	ontoIndexer *OntologyRAGIndexer        // optional: indexes ontology nodes alongside entities

	mu      sync.Mutex
	lastRun map[string]time.Time
}

// NewRAGIndexService constructs a RAGIndexService. All arguments are required.
func NewRAGIndexService(
	reader domainmap.EntityReader,
	relReader domainmap.RelationReader,
	ragPort domainmap.RAGSearchPort,
	clock domainmap.Clock,
) *RAGIndexService {
	return &RAGIndexService{
		reader:    reader,
		relReader: relReader,
		ragPort:   ragPort,
		clock:     clock,
		lastRun:   make(map[string]time.Time),
	}
}

// SetOrphanFileSource wires the skip of entities owned only by removable orphan layers.
func (s *RAGIndexService) SetOrphanFileSource(src domainmap.OrphanFileSource) { s.orphans = src }

// SetCorpusReconciler wires the cleanup that follows a complete run.
func (s *RAGIndexService) SetCorpusReconciler(r domainmap.CorpusReconciler) { s.reconcile = r }

// SetRichContextProvider wires optional ontology and docstring enrichment for indexed entities.
func (s *RAGIndexService) SetRichContextProvider(p RichEntityContextProvider) { s.richCtx = p }

// SetOntologyIndexer wires optional RAG indexing for ontology nodes.
func (s *RAGIndexService) SetOntologyIndexer(idx *OntologyRAGIndexer) { s.ontoIndexer = idx }

// IndexAll runs IndexAllWithProgress without a progress callback and returns the number of
// entities indexed.
func (s *RAGIndexService) IndexAll(ctx context.Context, workspaceID string, force bool) (int, error) {
	report, err := s.IndexAllWithProgress(ctx, workspaceID, force, nil)
	return report.Indexed, err
}

// IndexAllWithProgress lists the entities of workspaceID, leaves out those only a removable
// orphan layer owns, resolves call-graph relations and upserts one bounded document per
// remaining entity. Once every document is written it removes the chunks of entities that
// no longer exist and the chunks of an older revision of an indexed entity.
//
// onProgress, when not nil, is called with (0, total) after the list is fixed and with
// (done, total) after each batch; total counts the entities that are indexed.
// ErrReindexRateLimited is returned within the cooldown unless force is true. The cooldown
// starts only when the whole run, cleanup included, succeeded; when the cleanup alone fails
// the error names it and the report still counts the documents written.
func (s *RAGIndexService) IndexAllWithProgress(ctx context.Context, workspaceID string, force bool, onProgress func(indexed, total int)) (RAGIndexReport, error) {
	now := s.clock.Now()
	if err := s.checkRateLimit(workspaceID, now, force); err != nil {
		return RAGIndexReport{}, err
	}

	entities, err := s.reader.List(ctx, workspaceID)
	if err != nil {
		return RAGIndexReport{}, fmt.Errorf("domainmap rag-index: list entities: %w", err)
	}
	entities, skipped, err := s.withoutOrphans(ctx, workspaceID, entities)
	if err != nil {
		return RAGIndexReport{}, fmt.Errorf("domainmap rag-index: orphan files: %w", err)
	}
	report := RAGIndexReport{SkippedOrphan: skipped}

	total := len(entities)
	if onProgress != nil {
		onProgress(0, total)
	}

	calls, calledBy, err := s.buildCallMaps(ctx, workspaceID)
	if err != nil {
		return report, fmt.Errorf("domainmap rag-index: list relations: %w", err)
	}

	docs, revisions := s.buildIndexDocs(ctx, workspaceID, entities, calls, calledBy)

	// Index in groups of ragIndexBatchSize (CD-RAG-INDEX-BATCH-TIMEOUT-FIX): each
	// group is embedded via a single batched call and upserted immediately, so a
	// failure partway through a large workspace leaves prior groups durably
	// indexed instead of discarding all progress.
	for start := 0; start < len(docs); start += ragIndexBatchSize {
		end := start + ragIndexBatchSize
		if end > len(docs) {
			end = len(docs)
		}
		if err := s.ragPort.IndexDocsBatch(ctx, docs[start:end]); err != nil {
			return report, fmt.Errorf("domainmap rag-index: index batch [%d:%d]: %w", start, end, err)
		}
		if onProgress != nil {
			onProgress(end, total)
		}
	}
	report.Indexed = len(entities)

	if s.ontoIndexer != nil {
		if _, err := s.ontoIndexer.IndexNodes(ctx, workspaceID, nil); err == nil {
			// Best-effort: ontology node indexing enriches retrieval without aborting code indexing.
		}
	}

	if s.reconcile != nil {
		cleaned, err := s.reconcile.ReconcileCorpus(ctx, workspaceID, revisions)
		report.DeletedStale, report.MoreStale = int(cleaned.Total()), cleaned.More
		if err != nil {
			return report, fmt.Errorf("domainmap rag-index: indexed %d entities but the stale-document cleanup failed (the index is complete; a new run is allowed at once): %w", report.Indexed, err)
		}
	}

	s.recordRun(workspaceID, now)
	return report, nil
}

// withoutOrphans drops the entities whose file only a removable orphan layer owns. An entity
// of a blocked layer, or one whose row points at a file a live layer lists, is kept. A source
// that fails fails the run: it must not be read as "nothing is orphaned".
func (s *RAGIndexService) withoutOrphans(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) ([]domainmap.CodeEntity, int, error) {
	if s.orphans == nil {
		return entities, 0, nil
	}
	files, err := s.orphans.RemovableOrphanFiles(ctx, workspaceID)
	if err != nil {
		return nil, 0, err
	}
	if len(files) == 0 {
		return entities, 0, nil
	}
	kept := make([]domainmap.CodeEntity, 0, len(entities))
	for _, e := range entities {
		if _, orphan := files[e.File]; orphan && e.File != "" {
			continue
		}
		kept = append(kept, e)
	}
	return kept, len(entities) - len(kept), nil
}

// Cooldown checks whether workspaceID is within the rate-limit window without
// performing any indexing. Returns domainmap.ErrReindexRateLimited when the
// cooldown has not elapsed and force is false; returns nil when a new index
// run is allowed (force always allows it, bypassing the cooldown only — the
// caller's own concurrent-job guard, if any, still applies).
func (s *RAGIndexService) Cooldown(workspaceID string, force bool) error {
	return s.checkRateLimit(workspaceID, s.clock.Now(), force)
}

// buildCallMaps returns calls and calledBy maps keyed by entity FQN,
// derived from RelationKindCalls edges in the workspace.
func (s *RAGIndexService) buildCallMaps(ctx context.Context, workspaceID string) (map[string][]string, map[string][]string, error) {
	relations, err := s.relReader.List(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	calls := make(map[string][]string)
	calledBy := make(map[string][]string)
	for _, r := range relations {
		if r.Kind != domainmap.RelationKindCalls {
			continue
		}
		calls[r.From] = append(calls[r.From], r.To)
		calledBy[r.To] = append(calledBy[r.To], r.From)
	}
	return calls, calledBy, nil
}

func (s *RAGIndexService) checkRateLimit(workspaceID string, now time.Time, force bool) error {
	if force {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, ok := s.lastRun[workspaceID]; ok && now.Sub(last) < reindexCooldown {
		return domainmap.ErrReindexRateLimited
	}
	return nil
}

func (s *RAGIndexService) recordRun(workspaceID string, t time.Time) {
	s.mu.Lock()
	s.lastRun[workspaceID] = t
	s.mu.Unlock()
}

func (s *RAGIndexService) buildIndexDocs(
	ctx context.Context,
	workspaceID string,
	entities []domainmap.CodeEntity,
	calls, calledBy map[string][]string,
) ([]domainmap.RAGIndexDoc, map[string]string) {
	var enriched map[string]domainmap.RichEntityContext
	if s.richCtx != nil && len(entities) > 0 {
		if m, err := s.richCtx.EnrichEntities(ctx, workspaceID, entities); err == nil {
			enriched = m
		}
	}
	docs := make([]domainmap.RAGIndexDoc, len(entities))
	revisions := make(map[string]string, len(entities))
	for i, e := range entities {
		if enriched != nil {
			rctx := enriched[e.FQN]
			rctx.Calls = append(append([]string(nil), rctx.Calls...), calls[e.FQN]...)
			rctx.CalledBy = append(append([]string(nil), rctx.CalledBy...), calledBy[e.FQN]...)
			doc := domainmap.BuildRichEntityDoc(e, rctx)
			revisions[e.FQN] = doc.Revision
			tags := map[string]string{
				"domain_map":             "true",
				"entity_id":              e.FQN,
				"entity_fqn":             e.FQN,
				"entity_kind":            string(e.Kind),
				"bounded_context":        e.Package,
				"workspace_id":           e.WorkspaceID,
				"calls":                  doc.Calls,
				"called_by":              doc.CalledBy,
				"content_hash":           doc.ContentHash,
				domainmap.DocRevisionTag: doc.Revision,
			}
			maps.Copy(tags, doc.Tags)
			docs[i] = domainmap.RAGIndexDoc{ID: e.FQN, Content: doc.Content, Tags: tags}
			continue
		}
		doc := domainmap.BuildEntityDoc(e, calls[e.FQN], calledBy[e.FQN])
		revisions[e.FQN] = doc.Revision
		docs[i] = domainmap.RAGIndexDoc{
			ID:      e.FQN,
			Content: doc.Content,
			Tags: map[string]string{
				"domain_map":             "true",
				"entity_id":              e.FQN,
				"entity_fqn":             e.FQN,
				"entity_kind":            string(e.Kind),
				"bounded_context":        e.Package,
				"workspace_id":           e.WorkspaceID,
				"calls":                  doc.Calls,
				"called_by":              doc.CalledBy,
				domainmap.DocRevisionTag: doc.Revision,
			},
		}
	}
	return docs, revisions
}
