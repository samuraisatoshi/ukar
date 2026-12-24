package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Compile-time assertion — PgDeployGateRepo must satisfy deploy.GateRepo.
var _ deploy.GateRepo = (*PgDeployGateRepo)(nil)

// PgDeployGateRepo is the pgx/v5 adapter for deploy.GateRepo. Gates are stored
// in deploy_gates and keyed by (pipeline_id, stage, name). Evidence is a plain
// TEXT column. All SQL is fully parameterised (OWASP).
type PgDeployGateRepo struct {
	pool *pgxpool.Pool
}

// NewPgDeployGateRepo returns a gate repo backed by pool. The caller owns the
// pool lifetime. Gates are not workspace-scoped directly — they cascade from
// their parent pipeline which carries the workspace_id.
func NewPgDeployGateRepo(pool *pgxpool.Pool) *PgDeployGateRepo {
	return &PgDeployGateRepo{pool: pool}
}

// SaveGate upserts a gate by (pipeline_id, stage, name). When the gate reaches a
// terminal status the caller sets ResolvedAt; a zero value is stored as NULL.
func (r *PgDeployGateRepo) SaveGate(ctx context.Context, g deploy.Gate) error {
	const q = `
INSERT INTO deploy_gates (pipeline_id, stage, name, status, evidence, resolved_at)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (pipeline_id, stage, name) DO UPDATE SET
    status=EXCLUDED.status,
    evidence=EXCLUDED.evidence,
    resolved_at=EXCLUDED.resolved_at`

	if _, err := r.pool.Exec(ctx, q,
		g.Pipeline, string(g.Stage), g.Name,
		string(g.Status), g.Evidence, nullTime(g.ResolvedAt),
	); err != nil {
		return fmt.Errorf("pg_deploy_gate_repo: save pipeline=%q stage=%q name=%q: %w",
			g.Pipeline, g.Stage, g.Name, err)
	}
	return nil
}

// ListByPipeline returns all gates for the given pipeline ID ordered by
// (stage, name).
func (r *PgDeployGateRepo) ListByPipeline(ctx context.Context, pipelineID string) ([]deploy.Gate, error) {
	const q = `
SELECT pipeline_id, stage, name, status, evidence, resolved_at
FROM deploy_gates WHERE pipeline_id=$1 ORDER BY stage, name`
	return r.queryGates(ctx, q, pipelineID)
}

// ListByStage returns all gates for the given pipeline ID and stage ordered by
// name.
func (r *PgDeployGateRepo) ListByStage(ctx context.Context, pipelineID string, stage deploy.Stage) ([]deploy.Gate, error) {
	const q = `
SELECT pipeline_id, stage, name, status, evidence, resolved_at
FROM deploy_gates WHERE pipeline_id=$1 AND stage=$2 ORDER BY name`
	return r.queryGates(ctx, q, pipelineID, string(stage))
}

// queryGates executes a parameterised SELECT and scans the result into a Gate
// slice.
func (r *PgDeployGateRepo) queryGates(ctx context.Context, sql string, args ...any) ([]deploy.Gate, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_deploy_gate_repo: query: %w", err)
	}
	defer rows.Close()

	out := make([]deploy.Gate, 0)
	for rows.Next() {
		var (
			g              deploy.Gate
			status, stage  string
			resolvedAt     *time.Time
		)
		if err := rows.Scan(
			&g.Pipeline, &stage, &g.Name, &status, &g.Evidence, &resolvedAt,
		); err != nil {
			return nil, fmt.Errorf("pg_deploy_gate_repo: scan: %w", err)
		}
		g.Stage = deploy.Stage(stage)
		g.Status = deploy.GateStatus(status)
		if resolvedAt != nil {
			g.ResolvedAt = *resolvedAt
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
