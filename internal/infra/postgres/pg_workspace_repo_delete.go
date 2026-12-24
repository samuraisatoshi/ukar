package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// dependentsQuerier is the minimal surface CountDependents needs — satisfied by
// both *pgxpool.Pool (standalone reads) and pgx.Tx (the atomic check-then-delete
// path in DeleteChecked), so the exact same counting logic runs either way.
type dependentsQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// dependentsQuery counts, per category, rows that reference workspace id —
// the categories that represent real user work (kanban artifacts, KB, tips,
// envs, cloud projects, cross-workspace deps, side tasks, roadmap items, and
// child workspaces via parent_id). Deliberately excludes cache/telemetry/
// session tables (embeddings, rag_search_episodes, oracle_misses, dm_*,
// agent_presence, agent_environments, ctx_sessions/ctx_notes/ctx_todos,
// tool_execution_errors, domainmap_job_timestamps) — those are regenerable,
// not user-owned work, so orphaning them on a hard delete is acceptable
// (CD-WORKSPACE-DELETE design decision).
const dependentsQuery = `SELECT
	(SELECT count(*) FROM kb_epics WHERE workspace_id=$1),
	(SELECT count(*) FROM kb_sprints WHERE workspace_id=$1),
	(SELECT count(*) FROM kb_cards WHERE workspace_id=$1),
	(SELECT count(*) FROM card_tasks WHERE workspace_id=$1),
	(SELECT count(*) FROM workspace_kb WHERE workspace_id=$1),
	(SELECT count(*) FROM workspace_tips WHERE workspace_id=$1),
	(SELECT count(*) FROM workspace_envs WHERE workspace_id=$1),
	(SELECT count(*) FROM workspace_cloud_projects WHERE workspace_id=$1),
	(SELECT count(*) FROM workspace_deps WHERE source_id=$1 OR target_id=$1),
	(SELECT count(*) FROM side_tasks WHERE workspace_id=$1),
	(SELECT count(*) FROM roadmap_items WHERE workspace_id=$1),
	(SELECT count(*) FROM workspaces WHERE parent_id=$1)`

func countDependents(ctx context.Context, q dependentsQuerier, id string) (map[string]int, error) {
	var epics, sprints, cards, cardtasks, kbEntries, tips, envs, cloudProjects, deps, sideTasks, roadmapItems, childWorkspaces int
	err := q.QueryRow(ctx, dependentsQuery, id).Scan(
		&epics, &sprints, &cards, &cardtasks, &kbEntries, &tips, &envs, &cloudProjects, &deps, &sideTasks, &roadmapItems, &childWorkspaces,
	)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.countDependents: %w", err)
	}
	all := map[string]int{
		"epics": epics, "sprints": sprints, "cards": cards, "cardtasks": cardtasks,
		"kb_entries": kbEntries, "tips": tips, "envs": envs, "cloud_projects": cloudProjects,
		"deps": deps, "side_tasks": sideTasks, "roadmap_items": roadmapItems, "child_workspaces": childWorkspaces,
	}
	nonZero := make(map[string]int, len(all))
	for k, v := range all {
		if v > 0 {
			nonZero[k] = v
		}
	}
	return nonZero, nil
}

// CountDependents returns the non-zero dependent categories for workspace id
// (CD-WORKSPACE-DELETE) — see dependentsQuery for the exact scope.
func (r *PgWorkspaceRepo) CountDependents(ctx context.Context, id string) (map[string]int, error) {
	return countDependents(ctx, r.pool, id)
}

// DeleteChecked atomically re-checks dependents and deletes the workspace in a
// single transaction (closing the race window between a standalone
// CountDependents call and Delete). When force is false and any dependent
// category is non-zero, the transaction is rolled back and the non-zero
// counts are returned WITHOUT deleting. force=true skips the check entirely
// and deletes unconditionally (dependents become orphaned — no manual
// cascade, per the CD-WORKSPACE-DELETE design decision).
func (r *PgWorkspaceRepo) DeleteChecked(ctx context.Context, id string, force bool) (map[string]int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.DeleteChecked: begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if !force {
		counts, err := countDependents(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if len(counts) > 0 {
			return counts, nil
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id=$1`, id); err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.DeleteChecked: delete: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.DeleteChecked: commit: %w", err)
	}
	return nil, nil
}
