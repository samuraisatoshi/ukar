package postgres

// pg_entity_role_store.go — the overlay of security roles of code entities (CD-DOMAINMAP-SECURITY-ROLES).

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.EntityRoleStore = (*PgEntityRoleStore)(nil)

// PgEntityRoleStore writes dm_entity_roles and dm_scope_role_coverage (migration 0159).
type PgEntityRoleStore struct{ pool *pgxpool.Pool }

// NewPgEntityRoleStore returns a store on pool.
func NewPgEntityRoleStore(pool *pgxpool.Pool) *PgEntityRoleStore {
	return &PgEntityRoleStore{pool: pool}
}

// ReplaceScopeRoles deletes the roles of fqns, inserts res.Roles and records the coverage counts, in one transaction.
// Persist upserts entities, so the cascade alone cannot remove a role that a changed body lost.
func (s *PgEntityRoleStore) ReplaceScopeRoles(ctx context.Context, workspaceID, scopeKey string, fqns []string, res domainmap.SecRoleScopeResult) error {
	if workspaceID == "" {
		return fmt.Errorf("pg_entity_role_store: empty workspace id")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_entity_role_store: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck — rollback on the failure path only
	if _, err := tx.Exec(ctx, `DELETE FROM dm_entity_roles WHERE workspace_id = $1 AND fqn = ANY($2::text[])`, workspaceID, fqns); err != nil {
		return fmt.Errorf("pg_entity_role_store: delete roles of %d entities: %w", len(fqns), err)
	}
	for _, r := range res.Roles {
		if _, err := tx.Exec(ctx, `INSERT INTO dm_entity_roles (workspace_id, fqn, role, rule_id, line) VALUES ($1, $2, $3, $4, $5)`,
			workspaceID, r.FQN, string(r.Role), r.RuleID, r.Line); err != nil {
			return fmt.Errorf("pg_entity_role_store: insert role %s of %q: %w", r.RuleID, r.FQN, err)
		}
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO dm_scope_role_coverage (workspace_id, scope_key, unplaced_matches, no_span_entities, large_files, outside_root, unreadable_files, rules_hash, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
ON CONFLICT (workspace_id, scope_key) DO UPDATE SET
    unplaced_matches = EXCLUDED.unplaced_matches, no_span_entities = EXCLUDED.no_span_entities, large_files = EXCLUDED.large_files,
    outside_root = EXCLUDED.outside_root, unreadable_files = EXCLUDED.unreadable_files,
    rules_hash = EXCLUDED.rules_hash, updated_at = now()`,
		workspaceID, scopeKey, res.Unplaced, res.NoSpanEntities, res.LargeFiles, res.OutsideRootFiles, res.UnreadableFiles, res.RulesHash); err != nil {
		return fmt.Errorf("pg_entity_role_store: coverage of scope %q: %w", scopeKey, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pg_entity_role_store: commit: %w", err)
	}
	return nil
}

var _ domainmap.RoleCoverageReader = (*PgEntityRoleStore)(nil)

// ScopeRoleCoverage reads dm_scope_role_coverage of a workspace, keyed by scope key.
func (s *PgEntityRoleStore) ScopeRoleCoverage(ctx context.Context, workspaceID string) (map[string]domainmap.ScopeRoleCoverage, error) {
	rows, err := s.pool.Query(ctx, `SELECT scope_key, unplaced_matches, no_span_entities, large_files, outside_root, unreadable_files, rules_hash
FROM dm_scope_role_coverage WHERE workspace_id = $1`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_entity_role_store: read coverage of %q: %w", workspaceID, err)
	}
	defer rows.Close()
	out := map[string]domainmap.ScopeRoleCoverage{}
	for rows.Next() {
		var key string
		var c domainmap.ScopeRoleCoverage
		if err := rows.Scan(&key, &c.UnplacedMatches, &c.NoSpanEntities, &c.LargeFiles, &c.OutsideRootFiles, &c.UnreadableFiles, &c.RulesHash); err != nil {
			return nil, fmt.Errorf("pg_entity_role_store: scan coverage: %w", err)
		}
		out[key] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_entity_role_store: coverage rows: %w", err)
	}
	return out, nil
}
