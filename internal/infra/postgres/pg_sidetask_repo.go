package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/sidetask"
)

// compile-time assertion
var _ sidetask.Repo = (*PgSideTaskRepo)(nil)

// PgSideTaskRepo is the pgx/v5 adapter for the sidetask.Repo port.
// All SQL is fully parameterised — no user data is concatenated into queries.
type PgSideTaskRepo struct{ pool *pgxpool.Pool }

// NewPgSideTaskRepo constructs a repo backed by pool.
func NewPgSideTaskRepo(pool *pgxpool.Pool) *PgSideTaskRepo {
	return &PgSideTaskRepo{pool: pool}
}

const sideTaskColumns = `id, workspace_id, title, category, parent_card, epic_id, sprint_id,
	session_id, reason, decision, action, expected_outcome, actual_outcome,
	failure_analysis, status, created_at, resolved_at`

// Save inserts a new SideTask and returns the record with the DB-generated ID.
func (r *PgSideTaskRepo) Save(ctx context.Context, t *sidetask.SideTask) (*sidetask.SideTask, error) {
	const q = `
		INSERT INTO side_tasks
			(workspace_id, title, category, parent_card, epic_id, sprint_id, session_id,
			 reason, decision, action, expected_outcome, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING ` + sideTaskColumns

	row := r.pool.QueryRow(ctx, q,
		t.WorkspaceID, t.Title, string(t.Category),
		nullText(t.ParentCard), nullText(t.EpicID), nullText(t.SprintID), nullText(t.SessionID),
		t.Reason, nullText(t.Decision), t.Action, t.ExpectedOutcome,
		string(sidetask.StatusOpen), t.CreatedAt,
	)
	return scanSideTask(row)
}

// Get retrieves a SideTask by ID scoped to workspaceID. Returns
// sidetask.ErrNotFound when absent or when the record belongs to a different
// workspace, preventing IDOR via sequential ST-NNNN identifiers.
func (r *PgSideTaskRepo) Get(ctx context.Context, id, workspaceID string) (*sidetask.SideTask, error) {
	const q = `SELECT ` + sideTaskColumns + ` FROM side_tasks WHERE id = $1 AND workspace_id = $2`
	row := r.pool.QueryRow(ctx, q, id, workspaceID)
	t, err := scanSideTask(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, sidetask.ErrNotFound
	}
	return t, err
}

// List returns SideTasks filtered by any non-zero fields in f.
func (r *PgSideTaskRepo) List(ctx context.Context, f sidetask.Filter) ([]*sidetask.SideTask, error) {
	args := []any{}
	where := "WHERE 1=1"
	idx := 1
	add := func(col, val string) {
		if val != "" {
			where += " AND " + col + " = $" + itoa(idx)
			args = append(args, val)
			idx++
		}
	}

	add("workspace_id", f.WorkspaceID)
	add("status", string(f.Status))
	add("category", string(f.Category))
	add("parent_card", f.ParentCard)
	add("sprint_id", f.SprintID)
	add("session_id", f.SessionID)

	q := `SELECT ` + sideTaskColumns + ` FROM side_tasks ` + where + ` ORDER BY created_at DESC`
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*sidetask.SideTask
	for rows.Next() {
		t, err := scanSideTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Close sets status, actual_outcome, failure_analysis, and resolved_at for an open SideTask.
// workspaceID scopes the disambiguation query so cross-workspace IDs resolve as not-found.
// Returns ErrNotFound or ErrAlreadyResolved when the precondition is violated.
func (r *PgSideTaskRepo) Close(ctx context.Context, id, workspaceID, actualOutcome, failureAnalysis string, status sidetask.Status, resolvedAt time.Time) error {
	const q = `
		UPDATE side_tasks
		SET    status = $1, actual_outcome = $2, failure_analysis = $3, resolved_at = $4
		WHERE  id = $5 AND workspace_id = $6 AND status = 'open'`

	tag, err := r.pool.Exec(ctx, q, string(status), actualOutcome, nullText(failureAnalysis), resolvedAt, id, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		existing, getErr := r.Get(ctx, id, workspaceID)
		if getErr != nil {
			return getErr
		}
		if existing.Status != sidetask.StatusOpen {
			return sidetask.ErrAlreadyResolved
		}
		return sidetask.ErrNotFound
	}
	return nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

type scanner interface {
	Scan(dest ...any) error
}

func scanSideTask(row scanner) (*sidetask.SideTask, error) {
	var (
		t                                                                    sidetask.SideTask
		parentCard, epicID, sprintID, sessionID, decision, actualOutcome, failureAnalysis *string
		resolvedAt                                                           *time.Time
		category, status                                                     string
	)
	err := row.Scan(
		&t.ID, &t.WorkspaceID, &t.Title, &category,
		&parentCard, &epicID, &sprintID, &sessionID,
		&t.Reason, &decision, &t.Action, &t.ExpectedOutcome, &actualOutcome,
		&failureAnalysis, &status, &t.CreatedAt, &resolvedAt,
	)
	if err != nil {
		return nil, err
	}
	t.Category = sidetask.Category(category)
	t.Status = sidetask.Status(status)
	if parentCard != nil {
		t.ParentCard = *parentCard
	}
	if epicID != nil {
		t.EpicID = *epicID
	}
	if sprintID != nil {
		t.SprintID = *sprintID
	}
	if sessionID != nil {
		t.SessionID = *sessionID
	}
	if decision != nil {
		t.Decision = *decision
	}
	if actualOutcome != nil {
		t.ActualOutcome = *actualOutcome
	}
	if failureAnalysis != nil {
		t.FailureAnalysis = *failureAnalysis
	}
	t.ResolvedAt = resolvedAt
	return &t, nil
}

func nullText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return string(digits[n])
	}
	return itoa(n/10) + string(digits[n%10])
}
