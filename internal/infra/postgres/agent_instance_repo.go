package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.AgentInstanceRepo = (*PgAgentInstanceRepo)(nil)

// PgAgentInstanceRepo implements AgentInstanceRepo using pgx.
type PgAgentInstanceRepo struct{ pool *pgxpool.Pool }

// NewPgAgentInstanceRepo returns a PgAgentInstanceRepo backed by pool.
func NewPgAgentInstanceRepo(pool *pgxpool.Pool) *PgAgentInstanceRepo {
	return &PgAgentInstanceRepo{pool: pool}
}

// Save upserts an AgentInstance.
func (r *PgAgentInstanceRepo) Save(ctx context.Context, i agentregistry.AgentInstance) error {
	const q = `
INSERT INTO agent_instances
    (id, profile_id, endpoint, status, current_load, last_heartbeat_at, registered_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (id) DO UPDATE SET
    endpoint          = EXCLUDED.endpoint,
    status            = EXCLUDED.status,
    current_load      = EXCLUDED.current_load,
    last_heartbeat_at = EXCLUDED.last_heartbeat_at`

	_, err := r.pool.Exec(ctx, q,
		string(i.ID),
		string(i.ProfileID),
		i.Endpoint,
		string(i.Status),
		i.CurrentLoad,
		i.LastHeartbeatAt,
		i.RegisteredAt,
	)
	if err != nil {
		return fmt.Errorf("agent_instance: save %q: %w", i.ID, err)
	}
	return nil
}

// FindByID returns an AgentInstance by ID.
func (r *PgAgentInstanceRepo) FindByID(ctx context.Context, id agentregistry.InstanceID) (agentregistry.AgentInstance, error) {
	const q = `
SELECT id, profile_id, endpoint, status, current_load, last_heartbeat_at, registered_at
FROM agent_instances WHERE id = $1`

	row := r.pool.QueryRow(ctx, q, string(id))
	i, err := scanInstance(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentregistry.AgentInstance{}, agentregistry.ErrInstanceNotFound
	}
	if err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("agent_instance: find %q: %w", id, err)
	}
	return i, nil
}

// FindByProfileID returns all instances for a given profile.
func (r *PgAgentInstanceRepo) FindByProfileID(ctx context.Context, profileID agentregistry.AgentProfileID) ([]agentregistry.AgentInstance, error) {
	const q = `
SELECT id, profile_id, endpoint, status, current_load, last_heartbeat_at, registered_at
FROM agent_instances WHERE profile_id = $1 ORDER BY registered_at`

	rows, err := r.pool.Query(ctx, q, string(profileID))
	if err != nil {
		return nil, fmt.Errorf("agent_instance: find by profile %q: %w", profileID, err)
	}
	return collectInstances(rows)
}

// FindLeastLoaded returns the healthy instance with the lowest current_load
// that serves capability. Uses FOR UPDATE SKIP LOCKED to prevent double-assignment
// under concurrent schedulers.
func (r *PgAgentInstanceRepo) FindLeastLoaded(ctx context.Context, capability string) (agentregistry.AgentInstance, error) {
	const q = `
SELECT ai.id, ai.profile_id, ai.endpoint, ai.status, ai.current_load,
       ai.last_heartbeat_at, ai.registered_at
FROM agent_instances ai
JOIN agent_profiles ap ON ap.id = ai.profile_id
WHERE ai.status = 'healthy'
  AND ap.capabilities @> ARRAY[$1::text]
ORDER BY ai.current_load ASC
LIMIT 1
FOR UPDATE OF ai SKIP LOCKED`

	row := r.pool.QueryRow(ctx, q, capability)
	i, err := scanInstance(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentregistry.AgentInstance{}, agentregistry.ErrInstanceNotFound
	}
	if err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("agent_instance: find least loaded: %w", err)
	}
	return i, nil
}

// FindHealthy returns all healthy instances.
func (r *PgAgentInstanceRepo) FindHealthy(ctx context.Context) ([]agentregistry.AgentInstance, error) {
	const q = `
SELECT id, profile_id, endpoint, status, current_load, last_heartbeat_at, registered_at
FROM agent_instances WHERE status = 'healthy' ORDER BY current_load ASC`

	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("agent_instance: find healthy: %w", err)
	}
	return collectInstances(rows)
}

// Delete removes an AgentInstance by ID.
func (r *PgAgentInstanceRepo) Delete(ctx context.Context, id agentregistry.InstanceID) error {
	_, err := r.pool.Exec(ctx, "DELETE FROM agent_instances WHERE id = $1", string(id))
	if err != nil {
		return fmt.Errorf("agent_instance: delete %q: %w", id, err)
	}
	return nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

type pgxScanner interface {
	Scan(dest ...any) error
}

func scanInstance(row pgxScanner) (agentregistry.AgentInstance, error) {
	var (
		i         agentregistry.AgentInstance
		id        string
		profileID string
		status    string
	)
	err := row.Scan(&id, &profileID, &i.Endpoint, &status,
		&i.CurrentLoad, &i.LastHeartbeatAt, &i.RegisteredAt)
	if err != nil {
		return agentregistry.AgentInstance{}, err
	}
	i.ID = agentregistry.InstanceID(id)
	i.ProfileID = agentregistry.AgentProfileID(profileID)
	i.Status = agentregistry.InstanceStatus(status)
	return i, nil
}

func collectInstances(rows pgx.Rows) ([]agentregistry.AgentInstance, error) {
	defer rows.Close()
	var out []agentregistry.AgentInstance
	for rows.Next() {
		i, err := scanInstance(rows)
		if err != nil {
			return nil, fmt.Errorf("agent_instance: scan: %w", err)
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
