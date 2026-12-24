package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Orphan-layer pruning: rules and decisions live in
// 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md (Decisions, Guarantees).

var _ domainmap.OrphanScopePruner = (*PgOrphanScopePruner)(nil)

const (
	orphanFileBatch    = 2000
	orphanFQNBatch     = 5000
	orphanLockTimeout  = "10s"
	orphanApplyTimeout = 15 * time.Minute
)

// PgOrphanScopePruner implements domainmap.OrphanScopePruner on one pgx
// transaction. All SQL is parameterised.
type PgOrphanScopePruner struct {
	pool *pgxpool.Pool
}

// NewPgOrphanScopePruner returns a pruner backed by pool.
func NewPgOrphanScopePruner(pool *pgxpool.Pool) *PgOrphanScopePruner {
	return &PgOrphanScopePruner{pool: pool}
}

// PruneOrphanScopes deletes, for every orphan layer present in the workspace,
// the entities whose file only orphan layers list, the relations whose source
// entity was just deleted, and the layer rows. apply=false rolls everything back.
func (p *PgOrphanScopePruner) PruneOrphanScopes(ctx context.Context, workspaceID string, orphanKeys []string, apply bool) (domainmap.OrphanPruneReport, error) {
	report := domainmap.OrphanPruneReport{WorkspaceID: workspaceID, Applied: apply}
	if len(orphanKeys) == 0 {
		return report, nil
	}
	if apply {
		// A client that gives up must not roll back a long removal and make every retry time out too.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), orphanApplyTimeout)
		defer cancel()
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return report, fmt.Errorf("pg_orphan_scope_pruner: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck — preview and failure paths roll back

	// SET cannot be parameterised; the value is a package constant.
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+orphanLockTimeout+"'"); err != nil {
		return report, orphanErr("set lock timeout", err)
	}

	states, err := orphanLoadScopes(ctx, tx, workspaceID, true)
	if err != nil {
		return report, orphanErr("load scopes", err)
	}
	// The same plan the index uses to skip entities: one rule for what may be removed.
	plan := domainmap.PlanOrphanRemoval(states, orphanKeys)
	if len(plan.Removable) == 0 && len(plan.Blocked) == 0 {
		return report, nil
	}

	report.Blocked = plan.Blocked
	keys := make([]string, 0, len(plan.Removable))
	for _, s := range plan.Removable {
		keys = append(keys, s.ScopeKey)
		layer := domainmap.NewPrunedLayer(s.ScopeKey)
		files := plan.Exclusive[s.ScopeKey]
		layer.Files = len(files)
		if err := orphanDeleteFiles(ctx, tx, workspaceID, files, &layer); err != nil {
			return report, orphanErr("delete layer data", err)
		}
		report.Layers = append(report.Layers, layer)
	}
	if len(keys) > 0 {
		const delScopes = `DELETE FROM dm_scope_state WHERE workspace_id = $1 AND scope_key = ANY($2::text[])`
		if _, err := tx.Exec(ctx, delScopes, workspaceID, keys); err != nil {
			return report, orphanErr("delete scope rows", err)
		}
	}
	report.Finalize()

	if !apply {
		return report, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return domainmap.OrphanPruneReport{WorkspaceID: workspaceID, Applied: apply}, orphanErr("commit", err)
	}
	return report, nil
}

// orphanQuerier is what the layer loader needs of a transaction or a pool.
type orphanQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// orphanLoadScopes reads every layer of the workspace. With lock it row-locks them
// (FOR UPDATE, inside a transaction), so a concurrent analysis cannot re-claim a file
// between the read and the delete; without it the read only informs a decision.
func orphanLoadScopes(ctx context.Context, db orphanQuerier, workspaceID string, lock bool) ([]domainmap.StampedScope, error) {
	q := `SELECT scope_key, file_list, updated_at FROM dm_scope_state WHERE workspace_id = $1 ORDER BY scope_key`
	if lock {
		q += " FOR UPDATE"
	}
	rows, err := db.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	states := make([]domainmap.StampedScope, 0)
	for rows.Next() {
		var (
			key       string
			raw       []byte
			updatedAt *time.Time
		)
		if err := rows.Scan(&key, &raw, &updatedAt); err != nil {
			return nil, err
		}
		s := domainmap.StampedScope{ScopeState: domainmap.ScopeState{WorkspaceID: workspaceID, ScopeKey: key}}
		if updatedAt != nil {
			s.UpdatedAt = *updatedAt
		}
		if raw != nil {
			if err := json.Unmarshal(raw, &s.FileList); err != nil {
				return nil, fmt.Errorf("file_list of scope %q: %w", key, err)
			}
		}
		states = append(states, s)
	}
	return states, rows.Err()
}

// orphanDeleteFiles removes, in bounded batches, the entities of files and the
// relations whose source entity was among them, adding the counts to layer.
func orphanDeleteFiles(ctx context.Context, tx pgx.Tx, workspaceID string, files []string, layer *domainmap.PrunedLayer) error {
	for start := 0; start < len(files); start += orphanFileBatch {
		end := start + orphanFileBatch
		if end > len(files) {
			end = len(files)
		}
		fqns, err := orphanDeleteEntities(ctx, tx, workspaceID, files[start:end])
		if err != nil {
			return err
		}
		layer.Entities += len(fqns)
		removed, err := orphanDeleteRelations(ctx, tx, workspaceID, fqns)
		if err != nil {
			return err
		}
		layer.Relations += removed
	}
	return nil
}

func orphanDeleteEntities(ctx context.Context, tx pgx.Tx, workspaceID string, files []string) ([]string, error) {
	const q = `DELETE FROM dm_entities WHERE workspace_id = $1 AND file = ANY($2::text[]) RETURNING fqn`
	rows, err := tx.Query(ctx, q, workspaceID, files)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fqns := make([]string, 0, len(files))
	for rows.Next() {
		var fqn string
		if err := rows.Scan(&fqn); err != nil {
			return nil, err
		}
		fqns = append(fqns, fqn)
	}
	return fqns, rows.Err()
}

func orphanDeleteRelations(ctx context.Context, tx pgx.Tx, workspaceID string, fqns []string) (int, error) {
	const q = `DELETE FROM dm_relations WHERE workspace_id = $1 AND from_fqn = ANY($2::text[])`
	removed := 0
	for start := 0; start < len(fqns); start += orphanFQNBatch {
		end := start + orphanFQNBatch
		if end > len(fqns) {
			end = len(fqns)
		}
		tag, err := tx.Exec(ctx, q, workspaceID, fqns[start:end])
		if err != nil {
			return removed, err
		}
		removed += int(tag.RowsAffected())
	}
	return removed, nil
}

// orphanErr wraps err with its step; lock waits, deadlocks and serialization
// failures surface as domainmap.ErrPruneConflict (retryable, nothing removed).
func orphanErr(step string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "40P01", "55P03", "40001":
			return fmt.Errorf("pg_orphan_scope_pruner: %s: %w (sqlstate %s)", step, domainmap.ErrPruneConflict, pgErr.Code)
		}
	}
	return fmt.Errorf("pg_orphan_scope_pruner: %s: %w", step, err)
}
