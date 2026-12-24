package postgres

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Search-corpus reconcile: 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decisions 2, 8, 9).

const corpusReconcileTimeout = 15 * time.Minute

// Chunks of entities the run wrote, whose revision differs from the one it wrote. The pairs
// (fqn, revision) come as two parallel arrays, so one statement covers a whole batch of
// entities. IS DISTINCT FROM also catches chunks with no revision tag (legacy rows).
const corpusStaleRevisionDelete = `DELETE FROM embeddings e
 USING unnest($2::text[], $3::text[]) AS w(fqn, rev)
 WHERE e.namespace = '` + domainmap.EntityVectorNamespace + `' AND e.metadata->>'domain_map' = 'true'
   AND e.metadata->>'workspace_id' = $1::text
   AND e.metadata->>'entity_id' = w.fqn
   AND e.metadata->>'` + domainmap.DocRevisionTag + `' IS DISTINCT FROM w.rev`

// PgCorpusReconciler implements domainmap.CorpusReconciler on the shared embeddings table.
type PgCorpusReconciler struct {
	pool   *pgxpool.Pool
	purger *PgVectorPurger
}

var _ domainmap.CorpusReconciler = (*PgCorpusReconciler)(nil)

// NewPgCorpusReconciler returns a reconciler; the caller owns the pool.
func NewPgCorpusReconciler(pool *pgxpool.Pool) *PgCorpusReconciler {
	return &PgCorpusReconciler{pool: pool, purger: NewPgVectorPurger(pool)}
}

// ReconcileCorpus removes the chunks of entities that no longer exist, then, for every entity
// in revisions, the chunks of another revision. Each step re-evaluates its predicate at delete
// time, so it is safe next to a running analysis and idempotent.
func (r *PgCorpusReconciler) ReconcileCorpus(ctx context.Context, workspaceID string, revisions map[string]string) (domainmap.CorpusReconcileReport, error) {
	report := domainmap.CorpusReconcileReport{WorkspaceID: workspaceID}
	if strings.TrimSpace(workspaceID) == "" {
		return report, fmt.Errorf("postgres: reconcile corpus: workspace_id is required")
	}
	// Detached from the job: a run that used its whole budget indexing must still be cleaned.
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), corpusReconcileTimeout)
	defer cancel()

	vanished, more, err := r.purger.purge(runCtx, workspaceID, ghostPopulation{predicate: corpusGhostPredicate})
	report.Vanished, report.More = vanished, more
	if err != nil {
		return report, fmt.Errorf("postgres: reconcile corpus ws=%q: remove vanished chunks: %w", workspaceID, err)
	}

	fqns := make([]string, 0, len(revisions))
	for fqn := range revisions {
		fqns = append(fqns, fqn)
	}
	sort.Strings(fqns)
	for start := 0; start < len(fqns); start += domainmap.CorpusRevisionBatch {
		end := min(start+domainmap.CorpusRevisionBatch, len(fqns))
		batch := fqns[start:end]
		revs := make([]string, len(batch))
		for i, fqn := range batch {
			revs[i] = revisions[fqn]
		}
		tag, err := r.pool.Exec(runCtx, corpusStaleRevisionDelete, workspaceID, batch, revs)
		report.RevisionStatements++
		if err != nil {
			return report, fmt.Errorf("postgres: reconcile corpus ws=%q: remove stale revisions at %d (removed so far %d): %w",
				workspaceID, start, report.StaleRevision, err)
		}
		report.StaleRevision += tag.RowsAffected()
	}
	return report, nil
}
