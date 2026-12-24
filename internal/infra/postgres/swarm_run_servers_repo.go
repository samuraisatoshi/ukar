package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/infra/swarmopencode"
)

var _ swarmopencode.Recorder = (*PgSwarmRunServerRepo)(nil)

// PgSwarmRunServerRepo implements swarmopencode.Recorder over the UNLOGGED
// swarm_run_servers table (CD-SWARM-OPENCODE-WIRING, migration 0115). Like
// agent_environments, this is a best-effort observability shadow of
// in-memory Supervisor state — writes are low-volume and non-critical, so a
// process restart or Postgres crash losing these rows never affects a
// running opencode serve process.
type PgSwarmRunServerRepo struct {
	pool *pgxpool.Pool
}

// NewPgSwarmRunServerRepo returns a swarm run server registry backed by pool.
// workspace_id is carried per-row on the Record (like agent_environments), not
// a scoping key on the repo itself — run_id alone is the durable primary key.
func NewPgSwarmRunServerRepo(pool *pgxpool.Pool) *PgSwarmRunServerRepo {
	return &PgSwarmRunServerRepo{pool: pool}
}

const swarmRunServerUpsert = `
INSERT INTO swarm_run_servers (run_id, workspace_id, port, pid, created_at, last_seen)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (run_id) DO UPDATE SET
    workspace_id = EXCLUDED.workspace_id,
    port         = EXCLUDED.port,
    pid          = EXCLUDED.pid,
    last_seen    = EXCLUDED.last_seen`

// Upsert write-throughs rec. created_at keeps its stored value on conflict —
// only last_seen and the mutable port/pid advance.
func (r *PgSwarmRunServerRepo) Upsert(ctx context.Context, rec swarmopencode.Record) error {
	if _, err := r.pool.Exec(ctx, swarmRunServerUpsert,
		rec.RunID, rec.WorkspaceID, rec.Port, rec.PID, rec.CreatedAt, rec.LastSeen,
	); err != nil {
		return fmt.Errorf("swarm_run_servers: upsert %q: %w", rec.RunID, err)
	}
	return nil
}

// Delete removes runID's row once its opencode serve process has been stopped.
func (r *PgSwarmRunServerRepo) Delete(ctx context.Context, runID string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM swarm_run_servers WHERE run_id = $1`, runID); err != nil {
		return fmt.Errorf("swarm_run_servers: delete %q: %w", runID, err)
	}
	return nil
}
