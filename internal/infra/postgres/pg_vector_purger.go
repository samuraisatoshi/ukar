package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

const (
	vectorPurgeBatch   = 2000
	vectorPurgeCap     = 200_000
	vectorPurgeTimeout = 15 * time.Minute
)

// Ghost-vector predicates: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md (Decisions 1).
// Entity vectors take $1 workspace and $2 id prefix; the suffix arm keeps a vector
// whose entity still waits to be linked.
const entityGhostPredicate = `e.workspace_id = $1::text AND e.namespace = '` + domainmap.EntityVectorNamespace + `'
 AND starts_with(e.id, $2::text)
 AND NOT EXISTS (SELECT 1 FROM dm_entities d WHERE d.workspace_id = $1::text AND d.fqn = substr(e.id, length($2::text) + 1))
 AND NOT EXISTS (SELECT 1 FROM dm_entities d WHERE d.workspace_id = $1::text AND d.embedding_id = e.id)`

// Search-corpus chunks take $1 workspace (carried in metadata, not in the column).
const corpusGhostPredicate = `e.namespace = '` + domainmap.EntityVectorNamespace + `' AND e.metadata->>'domain_map' = 'true'
 AND e.metadata->>'workspace_id' = $1::text
 AND NOT EXISTS (SELECT 1 FROM dm_entities d WHERE d.workspace_id = $1::text AND d.fqn = e.metadata->>'entity_id')`

// ghostPopulation is one vector population: a predicate over alias e whose $1 is
// the workspace and whose remaining parameters are args.
type ghostPopulation struct {
	predicate string
	args      []any
}

func (g ghostPopulation) nextParam() int { return len(g.args) + 2 }

// PgVectorPurger implements domainmap.VectorPurger on the shared embeddings table.
type PgVectorPurger struct {
	pool *pgxpool.Pool
}

var _ domainmap.VectorPurger = (*PgVectorPurger)(nil)

// NewPgVectorPurger returns a purger; the caller owns the pool.
func NewPgVectorPurger(pool *pgxpool.Pool) *PgVectorPurger { return &PgVectorPurger{pool: pool} }

// PurgeGhostVectors counts (apply=false) or removes (apply=true) the ghost vectors of
// workspaceID. Apply re-evaluates the predicates and never replays a preview.
func (p *PgVectorPurger) PurgeGhostVectors(ctx context.Context, workspaceID string, apply bool) (domainmap.VectorPurgeReport, error) {
	report := domainmap.VectorPurgeReport{WorkspaceID: workspaceID, Applied: apply}
	if strings.TrimSpace(workspaceID) == "" {
		return report, fmt.Errorf("postgres: purge ghost vectors: workspace_id is required")
	}
	entity := ghostPopulation{predicate: entityGhostPredicate, args: []any{domainmap.EntityVectorIDPrefix(workspaceID)}}
	corpus := ghostPopulation{predicate: corpusGhostPredicate}

	if !apply {
		var err error
		if report.EntityVectors, err = p.count(ctx, workspaceID, entity); err != nil {
			return report, fmt.Errorf("postgres: count entity ghost vectors ws=%q: %w", workspaceID, err)
		}
		if report.CorpusVectors, err = p.count(ctx, workspaceID, corpus); err != nil {
			return report, fmt.Errorf("postgres: count corpus ghost vectors ws=%q: %w", workspaceID, err)
		}
		return report, nil
	}

	// Detached from the client so a timeout cannot stop a half-done purge.
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), vectorPurgeTimeout)
	defer cancel()

	removed, more, err := p.purge(runCtx, workspaceID, entity)
	report.EntityVectors = removed
	if err != nil {
		return report, fmt.Errorf("postgres: purge entity ghost vectors ws=%q: %w", workspaceID, err)
	}
	report.More = more
	removed, more, err = p.purge(runCtx, workspaceID, corpus)
	report.CorpusVectors = removed
	if err != nil {
		return report, fmt.Errorf("postgres: purge corpus ghost vectors ws=%q: %w", workspaceID, err)
	}
	report.More = report.More || more
	return report, nil
}

func withWorkspace(ws string, g ghostPopulation, extra ...any) []any {
	args := make([]any, 0, 1+len(g.args)+len(extra))
	args = append(args, ws)
	args = append(args, g.args...)
	return append(args, extra...)
}

func (p *PgVectorPurger) count(ctx context.Context, ws string, g ghostPopulation) (int64, error) {
	var n int64
	q := "SELECT count(*) FROM embeddings e WHERE " + g.predicate
	if err := p.pool.QueryRow(ctx, q, withWorkspace(ws, g)...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// purge collects ghost ids in one pass, then deletes them by primary key in batches,
// re-checking the predicate on every batch.
func (p *PgVectorPurger) purge(ctx context.Context, ws string, g ghostPopulation) (removed int64, more bool, err error) {
	ids, err := p.collect(ctx, ws, g)
	if err != nil {
		return 0, false, err
	}
	del := fmt.Sprintf("DELETE FROM embeddings e WHERE e.id = ANY($%d::text[]) AND %s", g.nextParam(), g.predicate)
	for start := 0; start < len(ids); start += vectorPurgeBatch {
		end := min(start+vectorPurgeBatch, len(ids))
		tag, execErr := p.pool.Exec(ctx, del, withWorkspace(ws, g, ids[start:end])...)
		if execErr != nil {
			return removed, false, fmt.Errorf("delete batch at %d (removed so far %d): %w", start, removed, execErr)
		}
		removed += tag.RowsAffected()
	}
	return removed, len(ids) >= vectorPurgeCap, nil
}

func (p *PgVectorPurger) collect(ctx context.Context, ws string, g ghostPopulation) ([]string, error) {
	q := fmt.Sprintf("SELECT e.id FROM embeddings e WHERE %s LIMIT $%d", g.predicate, g.nextParam())
	rows, err := p.pool.Query(ctx, q, withWorkspace(ws, g, vectorPurgeCap)...)
	if err != nil {
		return nil, fmt.Errorf("collect ghost ids: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan ghost id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
