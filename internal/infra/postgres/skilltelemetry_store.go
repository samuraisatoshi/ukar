package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

var _ skilltelemetry.Store = (*PgSkillTelemetryStore)(nil)

// PgSkillTelemetryStore persists skill-invocation telemetry
// (skilltelemetry_invocations, migration 0135).
type PgSkillTelemetryStore struct {
	pool *pgxpool.Pool
}

// NewPgSkillTelemetryStore returns a store backed by pool.
func NewPgSkillTelemetryStore(pool *pgxpool.Pool) *PgSkillTelemetryStore {
	return &PgSkillTelemetryStore{pool: pool}
}

// Save inserts a new invocation row.
func (r *PgSkillTelemetryStore) Save(ctx context.Context, inv skilltelemetry.Invocation) error {
	const q = `
INSERT INTO skilltelemetry_invocations (id, workspace_id, skill_name, card_id, card_task_id, invoked_at, outcome)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err := r.pool.Exec(ctx, q, inv.ID, inv.WorkspaceID, inv.SkillName, inv.CardID, inv.CardTaskID, inv.InvokedAt, string(inv.Outcome))
	if err != nil {
		return fmt.Errorf("pg_skilltelemetry_store: save: %w", err)
	}
	return nil
}

// Get returns the invocation with the given id, or skilltelemetry.ErrNotFound.
func (r *PgSkillTelemetryStore) Get(ctx context.Context, id string) (skilltelemetry.Invocation, error) {
	const q = `
SELECT id, workspace_id, skill_name, card_id, card_task_id, invoked_at, outcome, resolved_at
FROM skilltelemetry_invocations WHERE id = $1`
	row := r.pool.QueryRow(ctx, q, id)
	inv, err := scanInvocation(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return skilltelemetry.Invocation{}, skilltelemetry.ErrNotFound
		}
		return skilltelemetry.Invocation{}, fmt.Errorf("pg_skilltelemetry_store: get %s: %w", id, err)
	}
	return inv, nil
}

// UpdateOutcome settles an invocation's outcome and resolved_at.
func (r *PgSkillTelemetryStore) UpdateOutcome(ctx context.Context, id string, outcome skilltelemetry.Outcome, resolvedAt time.Time) error {
	const q = `UPDATE skilltelemetry_invocations SET outcome = $2, resolved_at = $3 WHERE id = $1`
	_, err := r.pool.Exec(ctx, q, id, string(outcome), resolvedAt)
	if err != nil {
		return fmt.Errorf("pg_skilltelemetry_store: update outcome %s: %w", id, err)
	}
	return nil
}

// FindUnresolvedByCardTask returns every Outcome=unknown invocation for
// cardTaskID. An empty cardTaskID always returns no rows (the column default
// is ”, so an unfiltered match would otherwise incorrectly resolve
// no-cardtask invocations).
func (r *PgSkillTelemetryStore) FindUnresolvedByCardTask(ctx context.Context, cardTaskID string) ([]skilltelemetry.Invocation, error) {
	if cardTaskID == "" {
		return nil, nil
	}
	return r.findUnresolved(ctx, "card_task_id", cardTaskID)
}

// FindUnresolvedByCard returns every Outcome=unknown invocation for cardID.
// An empty cardID always returns no rows, same rationale as
// FindUnresolvedByCardTask.
func (r *PgSkillTelemetryStore) FindUnresolvedByCard(ctx context.Context, cardID string) ([]skilltelemetry.Invocation, error) {
	if cardID == "" {
		return nil, nil
	}
	return r.findUnresolved(ctx, "card_id", cardID)
}

func (r *PgSkillTelemetryStore) findUnresolved(ctx context.Context, column, value string) ([]skilltelemetry.Invocation, error) {
	q := fmt.Sprintf(`
SELECT id, workspace_id, skill_name, card_id, card_task_id, invoked_at, outcome, resolved_at
FROM skilltelemetry_invocations WHERE %s = $1 AND outcome = 'unknown'`, column)
	rows, err := r.pool.Query(ctx, q, value)
	if err != nil {
		return nil, fmt.Errorf("pg_skilltelemetry_store: find unresolved by %s: %w", column, err)
	}
	defer rows.Close()

	var out []skilltelemetry.Invocation
	for rows.Next() {
		inv, err := scanInvocation(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_skilltelemetry_store: scan: %w", err)
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// EfficacyReport aggregates invocation outcomes by skill_name for
// workspaceID within the half-open window [since, until). SuccessRate =
// success / (success + failure); rows still Outcome=unknown count toward
// Total but are excluded from that denominator since they have no verdict
// yet. One row per distinct skill_name that has at least one invocation in
// the window.
func (r *PgSkillTelemetryStore) EfficacyReport(ctx context.Context, workspaceID string, since, until time.Time) ([]skilltelemetry.SkillEfficacy, error) {
	const q = `
SELECT skill_name,
       COUNT(*) AS total,
       COUNT(*) FILTER (WHERE outcome = 'success') AS success,
       COUNT(*) FILTER (WHERE outcome = 'failure') AS failure
FROM skilltelemetry_invocations
WHERE workspace_id = $1 AND invoked_at >= $2 AND invoked_at < $3
GROUP BY skill_name
ORDER BY skill_name`
	rows, err := r.pool.Query(ctx, q, workspaceID, since, until)
	if err != nil {
		return nil, fmt.Errorf("pg_skilltelemetry_store: efficacy report: %w", err)
	}
	defer rows.Close()

	var out []skilltelemetry.SkillEfficacy
	for rows.Next() {
		var e skilltelemetry.SkillEfficacy
		var total, success, failure int
		if err := rows.Scan(&e.SkillName, &total, &success, &failure); err != nil {
			return nil, fmt.Errorf("pg_skilltelemetry_store: efficacy report scan: %w", err)
		}
		e.Total, e.Success, e.Failure = total, success, failure
		if resolved := success + failure; resolved > 0 {
			e.SuccessRate = float64(success) / float64(resolved)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// scanInvocation uses the rowScanner abstraction (pg_entity_repo.go) so it
// works for both Get (QueryRow) and the list queries (Query).

func scanInvocation(row rowScanner) (skilltelemetry.Invocation, error) {
	var inv skilltelemetry.Invocation
	var outcome string
	if err := row.Scan(&inv.ID, &inv.WorkspaceID, &inv.SkillName, &inv.CardID, &inv.CardTaskID, &inv.InvokedAt, &outcome, &inv.ResolvedAt); err != nil {
		return skilltelemetry.Invocation{}, err
	}
	inv.Outcome = skilltelemetry.Outcome(outcome)
	return inv, nil
}
