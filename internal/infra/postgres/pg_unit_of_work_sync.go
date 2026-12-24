package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Scope replacement rules: obsidian-vault/13-Formal-Specs/CD-DOMAINMAP-INVARIANTS-SYNC/report.md.
// The cover of a scope run is the old file list of the scope plus the files of this run.
// Relation ownership by scope: obsidian-vault/12-Scope-Docs/CD-DOMAINMAP-RELATION-OWNERSHIP.md.

// uowScopeCover returns the files that the scope run owns. No earlier run gives only the new files.
func uowScopeCover(ctx context.Context, tx pgx.Tx, s domainmap.ScopeState) ([]string, error) {
	var raw []byte
	err := tx.QueryRow(ctx,
		`SELECT file_list FROM dm_scope_state WHERE workspace_id = $1 AND scope_key = $2`,
		s.WorkspaceID, s.ScopeKey).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("pg_unit_of_work: read scope file_list ws=%q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
	}
	var old []string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &old); err != nil {
			return nil, fmt.Errorf("pg_unit_of_work: decode scope file_list ws=%q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
		}
	}
	return unionStrings(old, s.FileList), nil
}

// uowReleaseRelations removes the claim of the scope on every relation it claims, then deletes each relation with no claim.
// It must run before uowDeleteStaleEntities, because a legacy row is owned through the old entity rows.
func uowReleaseRelations(ctx context.Context, tx pgx.Tx, s domainmap.ScopeState, cover, runFQNs []string) error {
	const release = `UPDATE dm_relations SET scope_keys = array_remove(scope_keys, $2::text)
WHERE workspace_id = $1 AND $2::text = ANY(scope_keys)`
	if _, err := tx.Exec(ctx, release, s.WorkspaceID, s.ScopeKey); err != nil {
		return fmt.Errorf("pg_unit_of_work: release relations ws=%q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
	}
	// A legacy row (scope_keys NULL) of a caller in the cover or in the run goes only by a type-check run,
	// or when the workspace has no type-check scope.
	const drop = `DELETE FROM dm_relations r
WHERE r.workspace_id = $1
  AND (cardinality(r.scope_keys) = 0
       OR (r.scope_keys IS NULL
           AND (r.from_fqn = ANY($3::text[])
                OR EXISTS (SELECT 1 FROM dm_entities e
                           WHERE e.workspace_id = $1 AND e.fqn = r.from_fqn AND e.file = ANY($2::text[])))
           AND ($4::bool OR NOT EXISTS (SELECT 1 FROM dm_scope_state st
                                        WHERE st.workspace_id = $1 AND st.last_mode = 'type_check'))))`
	typeCheck := s.LastMode == domainmap.ExtractModeTypeCheck
	if _, err := tx.Exec(ctx, drop, s.WorkspaceID, cover, runFQNs, typeCheck); err != nil {
		return fmt.Errorf("pg_unit_of_work: delete unowned relations ws=%q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
	}
	return nil
}

// uowDeleteStaleEntities deletes each entity in the cover that this run did not find.
// It returns the deleted fqns. An empty run clears the whole cover.
func uowDeleteStaleEntities(ctx context.Context, tx pgx.Tx, ws string, cover, runFQNs []string) ([]string, error) {
	const q = `
DELETE FROM dm_entities
WHERE workspace_id = $1 AND file = ANY($2::text[]) AND NOT (fqn = ANY($3::text[]))
RETURNING fqn`
	rows, err := tx.Query(ctx, q, ws, cover, runFQNs)
	if err != nil {
		return nil, fmt.Errorf("pg_unit_of_work: delete stale entities ws=%q: %w", ws, err)
	}
	removed, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("pg_unit_of_work: read deleted entities ws=%q: %w", ws, err)
	}
	return removed, nil
}

// uowDeleteDanglingCallees deletes the relations that point to an entity that this run deleted.
// A callee with no entity that this run did not delete (stdlib, third party) stays.
func uowDeleteDanglingCallees(ctx context.Context, tx pgx.Tx, ws string, removed []string) error {
	if len(removed) == 0 {
		return nil
	}
	const q = `DELETE FROM dm_relations WHERE workspace_id = $1 AND to_fqn = ANY($2::text[])`
	if _, err := tx.Exec(ctx, q, ws, removed); err != nil {
		return fmt.Errorf("pg_unit_of_work: delete dangling callees ws=%q: %w", ws, err)
	}
	return nil
}

func entityFQNs(entities []domainmap.CodeEntity) []string {
	out := make([]string, 0, len(entities))
	for _, e := range entities {
		out = append(out, e.FQN)
	}
	return out
}

func unionStrings(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, s := range list {
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				out = append(out, s)
			}
		}
	}
	return out
}
