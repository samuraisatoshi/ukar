package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Compile-time assertion — PgSprintRepo satisfies the SprintRepo port.
var _ kanban.SprintRepo = (*PgSprintRepo)(nil)

// PgSprintRepo is the pgx/v5 adapter for the SprintRepo port, scoped to a
// single workspace. All SQL is fully parameterised (OWASP).
type PgSprintRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgSprintRepo returns a sprint repo bound to workspaceID and backed by pool.
func NewPgSprintRepo(pool *pgxpool.Pool, workspaceID string) *PgSprintRepo {
	return &PgSprintRepo{pool: pool, workspaceID: workspaceID}
}

const sprintColumns = `id, name, goal, status, velocity_planned, velocity_actual,
	created_at, started_at, closed_at`

// SaveSprint upserts the sprint by ID (idempotent), stamping the repo workspace.
func (r *PgSprintRepo) SaveSprint(ctx context.Context, s kanban.Sprint) error {
	const q = `
INSERT INTO kb_sprints
    (id, workspace_id, name, goal, status, velocity_planned, velocity_actual,
     created_at, started_at, closed_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT (id, workspace_id) DO UPDATE SET
    name=EXCLUDED.name, goal=EXCLUDED.goal, status=EXCLUDED.status,
    velocity_planned=EXCLUDED.velocity_planned, velocity_actual=EXCLUDED.velocity_actual,
    started_at=EXCLUDED.started_at, closed_at=EXCLUDED.closed_at`
	if _, err := r.pool.Exec(ctx, q,
		s.ID, r.workspaceID, s.Name, s.Goal, string(s.Status),
		s.VelocityPlanned, s.VelocityActual,
		s.CreatedAt, nullTime(s.StartedAt), nullTime(s.ClosedAt),
	); err != nil {
		return fmt.Errorf("pg_sprint_repo: save id=%q: %w", s.ID, err)
	}
	return nil
}

// GetSprint returns the sprint by ID or kanban.ErrNotFound.
func (r *PgSprintRepo) GetSprint(ctx context.Context, id string) (kanban.Sprint, error) {
	q := `SELECT ` + sprintColumns + ` FROM kb_sprints WHERE workspace_id=$1 AND id=$2`
	s, err := scanSprint(r.pool.QueryRow(ctx, q, r.workspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return kanban.Sprint{}, kanban.ErrNotFound
	}
	if err != nil {
		return kanban.Sprint{}, fmt.Errorf("pg_sprint_repo: get id=%q: %w", id, err)
	}
	deps, err := r.loadDependencies(ctx, id)
	if err != nil {
		return kanban.Sprint{}, err
	}
	s.DependsOn = deps
	invariants, err := r.loadInvariants(ctx, id)
	if err != nil {
		return kanban.Sprint{}, err
	}
	s.Invariants = invariants
	return s, nil
}

// AddInvariant appends invariant to the sprint's ordered constraint list
// (idempotent — re-adding the same text is a no-op). Returns
// kanban.ErrEmptyInvariant for a blank string.
func (r *PgSprintRepo) AddInvariant(ctx context.Context, sprintID, invariant string) error {
	if invariant == "" {
		return kanban.ErrEmptyInvariant
	}
	const q = `
INSERT INTO kb_sprint_invariants (sprint_id, workspace_id, invariant, position)
SELECT $1, $2, $3, COALESCE(MAX(position), -1) + 1 FROM kb_sprint_invariants
    WHERE sprint_id=$1 AND workspace_id=$2
ON CONFLICT (sprint_id, workspace_id, invariant) DO NOTHING`
	if _, err := r.pool.Exec(ctx, q, sprintID, r.workspaceID, invariant); err != nil {
		return fmt.Errorf("pg_sprint_repo: add_invariant id=%q: %w", sprintID, err)
	}
	return nil
}

// RemoveInvariant removes an invariant from the sprint (no-op if absent).
func (r *PgSprintRepo) RemoveInvariant(ctx context.Context, sprintID, invariant string) error {
	const q = `DELETE FROM kb_sprint_invariants WHERE sprint_id=$1 AND invariant=$2 AND workspace_id=$3`
	if _, err := r.pool.Exec(ctx, q, sprintID, invariant, r.workspaceID); err != nil {
		return fmt.Errorf("pg_sprint_repo: remove_invariant id=%q: %w", sprintID, err)
	}
	return nil
}

func (r *PgSprintRepo) loadInvariants(ctx context.Context, id string) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT invariant FROM kb_sprint_invariants WHERE sprint_id=$1 AND workspace_id=$2 ORDER BY position`, id, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_sprint_repo: load invariants id=%q: %w", id, err)
	}
	defer rows.Close()
	invariants := []string{}
	for rows.Next() {
		var inv string
		if err := rows.Scan(&inv); err != nil {
			return nil, fmt.Errorf("pg_sprint_repo: scan invariant id=%q: %w", id, err)
		}
		invariants = append(invariants, inv)
	}
	return invariants, rows.Err()
}

// AddDependency records that sprintID depends on dependsOn (idempotent).
func (r *PgSprintRepo) AddDependency(ctx context.Context, sprintID, dependsOn string) error {
	const q = `
INSERT INTO kb_sprint_dependencies (sprint_id, workspace_id, target_id, relation)
VALUES ($1,$2,$3,'depends_on') ON CONFLICT (sprint_id, workspace_id, target_id, relation) DO NOTHING`
	if _, err := r.pool.Exec(ctx, q, sprintID, r.workspaceID, dependsOn); err != nil {
		return fmt.Errorf("pg_sprint_repo: add_dependency id=%q target=%q: %w", sprintID, dependsOn, err)
	}
	return nil
}

// RemoveDependency removes a sprint dependency link (no-op if absent).
func (r *PgSprintRepo) RemoveDependency(ctx context.Context, sprintID, dependsOn string) error {
	const q = `DELETE FROM kb_sprint_dependencies WHERE sprint_id=$1 AND target_id=$2 AND workspace_id=$3`
	if _, err := r.pool.Exec(ctx, q, sprintID, dependsOn, r.workspaceID); err != nil {
		return fmt.Errorf("pg_sprint_repo: remove_dependency id=%q target=%q: %w", sprintID, dependsOn, err)
	}
	return nil
}

func (r *PgSprintRepo) loadDependencies(ctx context.Context, id string) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT target_id FROM kb_sprint_dependencies WHERE sprint_id=$1 AND workspace_id=$2 ORDER BY target_id`, id, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_sprint_repo: load dependencies id=%q: %w", id, err)
	}
	defer rows.Close()
	deps := []string{}
	for rows.Next() {
		var target string
		if err := rows.Scan(&target); err != nil {
			return nil, fmt.Errorf("pg_sprint_repo: scan dependency id=%q: %w", id, err)
		}
		deps = append(deps, target)
	}
	return deps, rows.Err()
}

// ListSprints returns all sprints for the workspace ordered by creation time.
func (r *PgSprintRepo) ListSprints(ctx context.Context) ([]kanban.Sprint, error) {
	q := `SELECT ` + sprintColumns + ` FROM kb_sprints WHERE workspace_id=$1 ORDER BY created_at`
	rows, err := r.pool.Query(ctx, q, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_sprint_repo: list: %w", err)
	}
	defer rows.Close()
	out := make([]kanban.Sprint, 0)
	for rows.Next() {
		s, err := scanSprint(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_sprint_repo: scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListSprintsFiltered returns one page of sprints (newest-created first),
// optionally restricted by status and/or a case-insensitive name/ID substring,
// plus the total count matching those filters — the count query reuses the
// same WHERE clause as the page query so pagination math on the client stays
// consistent.
func (r *PgSprintRepo) ListSprintsFiltered(ctx context.Context, status kanban.SprintStatus, searchText string, limit, offset int) ([]kanban.Sprint, int, error) {
	where := "WHERE workspace_id=$1"
	args := []any{r.workspaceID}
	if status != "" {
		args = append(args, string(status))
		where += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if searchText != "" {
		args = append(args, "%"+searchText+"%")
		where += fmt.Sprintf(" AND (name ILIKE $%d OR id ILIKE $%d)", len(args), len(args))
	}

	var total int
	countQ := `SELECT COUNT(*) FROM kb_sprints ` + where
	if err := r.pool.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("pg_sprint_repo: list_filtered count: %w", err)
	}

	query := `SELECT ` + sprintColumns + ` FROM kb_sprints ` + where + ` ORDER BY created_at DESC`
	if limit > 0 {
		args = append(args, limit)
		query += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if offset > 0 {
		args = append(args, offset)
		query += fmt.Sprintf(" OFFSET $%d", len(args))
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("pg_sprint_repo: list_filtered: %w", err)
	}
	defer rows.Close()
	out := make([]kanban.Sprint, 0)
	for rows.Next() {
		s, err := scanSprint(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("pg_sprint_repo: list_filtered scan: %w", err)
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

func scanSprint(s rowScanner) (kanban.Sprint, error) {
	var (
		sp                  kanban.Sprint
		status              string
		startedAt, closedAt *time.Time
	)
	if err := s.Scan(&sp.ID, &sp.Name, &sp.Goal, &status,
		&sp.VelocityPlanned, &sp.VelocityActual,
		&sp.CreatedAt, &startedAt, &closedAt); err != nil {
		return kanban.Sprint{}, err
	}
	sp.Status = kanban.SprintStatus(status)
	if startedAt != nil {
		sp.StartedAt = *startedAt
	}
	if closedAt != nil {
		sp.ClosedAt = *closedAt
	}
	return sp, nil
}
