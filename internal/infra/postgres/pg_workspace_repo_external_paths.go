package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// syncExternalPaths replaces workspace_external_paths for w.ID with w.ExternalPaths
// (delete-then-reinsert, same pattern as cloud projects) inside the caller's
// transaction (CD-WORKSPACE-EXTERNAL-PATH-REGISTRY).
func syncExternalPaths(ctx context.Context, tx pgx.Tx, workspaceID string, paths []workspace.ExternalPathEntry) error {
	if _, err := tx.Exec(ctx, `DELETE FROM workspace_external_paths WHERE workspace_id=$1`, workspaceID); err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: delete external paths: %w", err)
	}
	for _, p := range paths {
		if _, err := tx.Exec(ctx,
			`INSERT INTO workspace_external_paths (workspace_id, path, reason, approved_at)
			 VALUES ($1,$2,$3,$4)
			 ON CONFLICT (workspace_id, path) DO UPDATE SET
			     reason=EXCLUDED.reason, approved_at=EXCLUDED.approved_at`,
			workspaceID, p.Path, nullStr(p.Reason), p.ApprovedAt,
		); err != nil {
			return fmt.Errorf("pg_workspace_repo.Save: upsert external path %q: %w", p.Path, err)
		}
	}
	return nil
}

// loadExternalPaths appends w's registered external paths from
// workspace_external_paths, ordered by approved_at for deterministic output.
func (r *PgWorkspaceRepo) loadExternalPaths(ctx context.Context, w *workspace.Workspace) error {
	rows, err := r.pool.Query(ctx,
		`SELECT path, reason, approved_at FROM workspace_external_paths
		 WHERE workspace_id=$1 ORDER BY approved_at`, w.ID.String())
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.loadExternalPaths: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p workspace.ExternalPathEntry
		var reason *string
		if err := rows.Scan(&p.Path, &reason, &p.ApprovedAt); err != nil {
			return err
		}
		if reason != nil {
			p.Reason = *reason
		}
		w.ExternalPaths = append(w.ExternalPaths, p)
	}
	return rows.Err()
}
