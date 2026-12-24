package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Compile-time assertion — PgGateRepo satisfies the GateRepo port.
var _ kanban.GateRepo = (*PgGateRepo)(nil)

// PgGateRepo is the pgx/v5 adapter for the GateRepo port. Gates are keyed by
// (card_id, phase, name); evidence is stored as TEXT to match the domain
// Gate.Evidence string. All SQL is fully parameterised (OWASP).
type PgGateRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgGateRepo returns a gate repo bound to workspaceID and backed by pool.
// Gates are scoped per workspace: since CD-738 kb_gates is keyed by
// (workspace_id, card_id, phase, name) because card_id alone is no longer a
// global identifier (kb_cards PK is composite (id, workspace_id)).
func NewPgGateRepo(pool *pgxpool.Pool, workspaceID string) *PgGateRepo {
	return &PgGateRepo{pool: pool, workspaceID: workspaceID}
}

// SaveGate upserts a gate by (card_id, phase, name). When the gate reaches a
// terminal status the caller sets ResolvedAt; a zero value is stored as NULL.

func (r *PgGateRepo) SaveGate(ctx context.Context, g kanban.Gate) error {
	const q = `
INSERT INTO kb_gates (card_id, workspace_id, phase, name, description, status, required, evidence, resolved_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (workspace_id, card_id, phase, name) DO UPDATE SET
    description=EXCLUDED.description, status=EXCLUDED.status, required=EXCLUDED.required, evidence=EXCLUDED.evidence, resolved_at=EXCLUDED.resolved_at`
	if _, err := r.pool.Exec(ctx, q,
		g.CardID, r.workspaceID, g.Phase, g.Name, g.Description, string(g.Status), g.Required, g.Evidence, nullTime(g.ResolvedAt),
	); err != nil {
		return fmt.Errorf("pg_gate_repo: save card=%q phase=%q name=%q: %w", g.CardID, g.Phase, g.Name, err)
	}
	return nil
}

// ListGates returns all gates for a card ordered by (phase, name).
func (r *PgGateRepo) ListGates(ctx context.Context, cardID string) ([]kanban.Gate, error) {
	const q = `
SELECT card_id, phase, name, description, status, required, evidence, resolved_at
FROM kb_gates WHERE card_id=$1 AND workspace_id=$2 ORDER BY phase, name`
	return r.queryGates(ctx, q, cardID, r.workspaceID)
}

// ListGatesByPhase returns the card's gates in a specific phase ordered by name.
func (r *PgGateRepo) ListGatesByPhase(ctx context.Context, cardID, phase string) ([]kanban.Gate, error) {
	const q = `
SELECT card_id, phase, name, description, status, required, evidence, resolved_at
FROM kb_gates WHERE card_id=$1 AND phase=$2 AND workspace_id=$3 ORDER BY name`
	return r.queryGates(ctx, q, cardID, phase, r.workspaceID)
}

func (r *PgGateRepo) queryGates(ctx context.Context, sql string, args ...any) ([]kanban.Gate, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_gate_repo: query: %w", err)
	}
	defer rows.Close()
	out := make([]kanban.Gate, 0)
	for rows.Next() {
		var (
			g          kanban.Gate
			status     string
			resolvedAt *time.Time
		)
		if err := rows.Scan(&g.CardID, &g.Phase, &g.Name, &g.Description, &status, &g.Required, &g.Evidence, &resolvedAt); err != nil {
			return nil, fmt.Errorf("pg_gate_repo: scan: %w", err)
		}
		g.Status = kanban.GateStatus(status)
		if resolvedAt != nil {
			g.ResolvedAt = *resolvedAt
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
