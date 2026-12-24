package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
)

var _ envregistry.Store = (*PgAgentEnvironmentsRepo)(nil)

// PgAgentEnvironmentsRepo implements envregistry.Store over the UNLOGGED
// agent_environments table (CD-1259, EP-121 W7). Provision/release writes are
// low-volume, but the durability model matches agent_presence: WAL-free and surviving a
// normal ukar-core process restart, so the environment registry outlives the in-memory
// provisioner maps.
type PgAgentEnvironmentsRepo struct{ pool *pgxpool.Pool }

// NewPgAgentEnvironmentsRepo returns an environment registry store backed by pool.
func NewPgAgentEnvironmentsRepo(pool *pgxpool.Pool) *PgAgentEnvironmentsRepo {
	return &PgAgentEnvironmentsRepo{pool: pool}
}

const envUpsert = `
INSERT INTO agent_environments
    (env_id, workspace_id, kind, branch, path, repo_root, owner, owner_kind, purpose, card_id, task_id, state, created_at, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
ON CONFLICT (env_id) DO UPDATE SET
    workspace_id = EXCLUDED.workspace_id,
    kind         = EXCLUDED.kind,
    branch       = EXCLUDED.branch,
    path         = EXCLUDED.path,
    repo_root    = EXCLUDED.repo_root,
    owner        = EXCLUDED.owner,
    owner_kind   = EXCLUDED.owner_kind,
    purpose      = EXCLUDED.purpose,
    card_id      = EXCLUDED.card_id,
    task_id      = EXCLUDED.task_id,
    state        = EXCLUDED.state,
    last_seen    = EXCLUDED.last_seen`

// Upsert write-throughs a record. created_at keeps its stored value on conflict (only
// last_seen and mutable attributes advance), matching the Registry's CreatedAt preservation.
func (r *PgAgentEnvironmentsRepo) Upsert(ctx context.Context, rec envregistry.EnvRecord) error {
	if _, err := r.pool.Exec(ctx, envUpsert,
		rec.EnvID, rec.WorkspaceID, string(rec.Kind), rec.Branch, rec.Path, rec.RepoRoot,
		rec.Owner, rec.OwnerKind, rec.Purpose, rec.CardID, rec.TaskID, string(rec.State),
		rec.CreatedAt, rec.LastSeen,
	); err != nil {
		return fmt.Errorf("agent_environments: upsert %q: %w", rec.EnvID, err)
	}
	return nil
}

// Delete removes an environment row on clean release/teardown or reap.
func (r *PgAgentEnvironmentsRepo) Delete(ctx context.Context, envID string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM agent_environments WHERE env_id = $1`, envID); err != nil {
		return fmt.Errorf("agent_environments: delete %q: %w", envID, err)
	}
	return nil
}

// LoadAll returns every persisted row — used to hydrate the in-memory registry on boot.
// Idle/orphan derivation and reconciliation stay in the Registry.
func (r *PgAgentEnvironmentsRepo) LoadAll(ctx context.Context) ([]envregistry.EnvRecord, error) {
	const q = `
SELECT env_id, workspace_id, kind, branch, path, repo_root, owner, owner_kind, purpose, card_id, task_id, state, created_at, last_seen
FROM agent_environments`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("agent_environments: loadall: %w", err)
	}
	defer rows.Close()
	var out []envregistry.EnvRecord
	for rows.Next() {
		var rec envregistry.EnvRecord
		var kind, state string
		if err := rows.Scan(
			&rec.EnvID, &rec.WorkspaceID, &kind, &rec.Branch, &rec.Path, &rec.RepoRoot,
			&rec.Owner, &rec.OwnerKind, &rec.Purpose, &rec.CardID, &rec.TaskID, &state,
			&rec.CreatedAt, &rec.LastSeen,
		); err != nil {
			return nil, fmt.Errorf("agent_environments: scan: %w", err)
		}
		rec.Kind = envregistry.Kind(kind)
		rec.State = envregistry.State(state)
		out = append(out, rec)
	}
	return out, rows.Err()
}
