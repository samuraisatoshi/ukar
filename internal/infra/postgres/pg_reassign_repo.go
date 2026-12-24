package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Compile-time assertion — PgReassignRepo satisfies the WorkspaceReassigner port.
var _ kanban.WorkspaceReassigner = (*PgReassignRepo)(nil)

// PgReassignRepo re-stamps the workspace_id of kanban entities across workspaces
// to remediate cross-workspace data leaks (EP-066 W2 / CD-685). Unlike the other
// pg kanban repos it is deliberately NOT bound to a single workspace: it moves a
// tree of entities from a source workspace to a target workspace. All SQL is
// fully parameterised (OWASP SQL-injection prevention); the only interpolated
// token is a trusted compile-time table name, never user input.
type PgReassignRepo struct {
	pool *pgxpool.Pool
}

// NewPgReassignRepo returns a reassign repo backed by pool.
func NewPgReassignRepo(pool *pgxpool.Pool) *PgReassignRepo {
	return &PgReassignRepo{pool: pool}
}

// ReassignTree moves the listed epics, sprints and cards from sourceWorkspaceID to
// targetWorkspaceID inside a single transaction. Properties (see FS-CD685):
//   - TargetWorkspaceExists: the target must be a registered workspace, else
//     kanban.ErrNotFound is returned and nothing is moved.
//   - TransactionAtomicity: every UPDATE commits together or the tx rolls back.
//   - Idempotence: each UPDATE is guarded by WHERE workspace_id = source, so a row
//     already moved (or never in the source) is silently skipped; re-running the
//     same call affects 0 rows.
//   - ReassignOrder: epics then sprints then cards. Order is immaterial under the
//     simple single-column FKs in force (migration 0060), but is kept to mirror
//     the formal spec and keep the operation easy to reason about.
func (r *PgReassignRepo) ReassignTree(
	ctx context.Context,
	sourceWorkspaceID, targetWorkspaceID string,
	epicIDs, sprintIDs, cardIDs []string,
) (kanban.ReassignResult, error) {
	var res kanban.ReassignResult
	if sourceWorkspaceID == "" || targetWorkspaceID == "" {
		return res, fmt.Errorf("pg_reassign_repo: source and target workspace are required")
	}
	if sourceWorkspaceID == targetWorkspaceID {
		return res, fmt.Errorf("pg_reassign_repo: source and target workspace are identical")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("pg_reassign_repo: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM workspaces WHERE id=$1)`, targetWorkspaceID,
	).Scan(&exists); err != nil {
		return res, fmt.Errorf("pg_reassign_repo: check target %q: %w", targetWorkspaceID, err)
	}
	if !exists {
		return res, fmt.Errorf("pg_reassign_repo: target workspace %q not registered: %w", targetWorkspaceID, kanban.ErrNotFound)
	}

	// CD-747: cascade epic→cards. Fold the cards that belong to the moved epics
	// (still in the source workspace) into the card set so they travel with their
	// epic instead of being orphaned in the source. Deduped against explicit
	// cardIDs. card_tasks of these cards follow below (CD-746).
	cardSet := cardIDs
	if len(epicIDs) > 0 {
		children, err := selectIDs(ctx, tx,
			`SELECT id FROM kb_cards WHERE workspace_id=$1 AND epic_id = ANY($2)`,
			sourceWorkspaceID, epicIDs)
		if err != nil {
			return res, fmt.Errorf("pg_reassign_repo: epic children: %w", err)
		}
		cardSet = unionIDs(cardIDs, children)
	}

	// CD-747: collision guard. With the composite PK (id, workspace_id), moving an
	// id into a target that already holds it raises 23505 → opaque 500. Pre-check
	// every affected table inside the tx and fail fast with ErrCollision (→ 409)
	// before any UPDATE, so the whole reassignment rolls back cleanly.
	taskIDs, err := selectIDs(ctx, tx,
		`SELECT id FROM card_tasks WHERE workspace_id=$1 AND card_id = ANY($2)`,
		sourceWorkspaceID, cardSet)
	if err != nil {
		return res, fmt.Errorf("pg_reassign_repo: task ids: %w", err)
	}
	for _, chk := range []struct {
		table string
		ids   []string
	}{
		{"kb_epics", epicIDs},
		{"kb_sprints", sprintIDs},
		{"kb_cards", cardSet},
		{"card_tasks", taskIDs},
	} {
		hits, err := collisionsInTarget(ctx, tx, chk.table, targetWorkspaceID, chk.ids)
		if err != nil {
			return res, err
		}
		if len(hits) > 0 {
			return res, fmt.Errorf("pg_reassign_repo: %s id(s) %v already exist in target %q: %w",
				chk.table, hits, targetWorkspaceID, kanban.ErrCollision)
		}
	}

	if res.Epics, err = reassignRows(ctx, tx, "kb_epics", sourceWorkspaceID, targetWorkspaceID, epicIDs); err != nil {
		return res, err
	}
	if res.Sprints, err = reassignRows(ctx, tx, "kb_sprints", sourceWorkspaceID, targetWorkspaceID, sprintIDs); err != nil {
		return res, err
	}
	if res.Cards, err = reassignRows(ctx, tx, "kb_cards", sourceWorkspaceID, targetWorkspaceID, cardSet); err != nil {
		return res, err
	}

	// CD-746: card_tasks follow their card. After moving the cards (including the
	// epic-cascade children, CD-747), re-stamp the card_tasks whose card_id is in
	// the moved set and still in the source workspace (idempotent).
	// card_task_contracts follow automatically via the composite FK ON UPDATE
	// CASCADE (CD-745). Only runs when at least one card moved.
	if len(cardSet) > 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE card_tasks SET workspace_id=$1 WHERE workspace_id=$2 AND card_id = ANY($3)`,
			targetWorkspaceID, sourceWorkspaceID, cardSet); err != nil {
			return res, fmt.Errorf("pg_reassign_repo: reassign card_tasks: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return res, fmt.Errorf("pg_reassign_repo: commit: %w", err)
	}
	return res, nil
}

// reassignRows re-stamps workspace_id for the given ids in one table, but only for
// rows currently in src (idempotence + safety guard). table is a trusted constant
// supplied by ReassignTree, never user input; src, dst and ids are parameterised.
func reassignRows(ctx context.Context, tx pgx.Tx, table, src, dst string, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	q := fmt.Sprintf(`UPDATE %s SET workspace_id=$1 WHERE workspace_id=$2 AND id = ANY($3)`, table)
	tag, err := tx.Exec(ctx, q, dst, src, ids)
	if err != nil {
		return 0, fmt.Errorf("pg_reassign_repo: reassign %s: %w", table, err)
	}
	return int(tag.RowsAffected()), nil
}

// collisionsInTarget returns the subset of ids that already exist (by primary id)
// in dst for table. table is a trusted compile-time constant; dst and ids are
// parameterised. Used by ReassignTree to fail fast with kanban.ErrCollision
// instead of letting a composite-PK UPDATE raise 23505 (CD-747).
func collisionsInTarget(ctx context.Context, tx pgx.Tx, table, dst string, ids []string) ([]string, error) {
	q := fmt.Sprintf(`SELECT id FROM %s WHERE workspace_id=$1 AND id = ANY($2)`, table)
	return selectIDs(ctx, tx, q, dst, ids)
}

// selectIDs runs a single-column id query (parameterised) and collects the ids.
// Returns nil for an empty id filter without touching the database.
func selectIDs(ctx context.Context, tx pgx.Tx, query, ws string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, query, ws, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// unionIDs returns the de-duplicated union of a and b, preserving order (a first).
func unionIDs(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, group := range [][]string{a, b} {
		for _, s := range group {
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

