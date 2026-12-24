package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
)

var _ appregistry.PresenceStore = (*PgSessionPresenceRepo)(nil)

// PgSessionPresenceRepo implements appregistry.PresenceStore over the UNLOGGED
// agent_presence table (CD-1131). Hi-frequency heartbeat upserts are cheap (no WAL)
// and the table survives a normal ukar-core process restart.
type PgSessionPresenceRepo struct{ pool *pgxpool.Pool }

// NewPgSessionPresenceRepo returns a presence repo backed by pool.
func NewPgSessionPresenceRepo(pool *pgxpool.Pool) *PgSessionPresenceRepo {
	return &PgSessionPresenceRepo{pool: pool}
}

// durableKind reports whether an entry has a durable (workspace, alias) identity;
// such entries collapse restarts by conflicting on the identity index (EP-120).
func durableKind(e appregistry.RosterEntry) bool {
	return (e.Kind == appregistry.KindFixed || e.Kind == appregistry.KindSpawned) &&
		e.WorkspaceID != "" && e.Alias != ""
}

const presenceInsert = `
INSERT INTO agent_presence
    (instance_id, session_id, workspace_id, kind, client, cwd, branch, model, alias, last_seen, last_heartbeat)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`

const presenceUpdate = ` DO UPDATE SET
    instance_id    = EXCLUDED.instance_id,
    session_id     = EXCLUDED.session_id,
    workspace_id   = EXCLUDED.workspace_id,
    kind           = EXCLUDED.kind,
    client         = EXCLUDED.client,
    cwd            = EXCLUDED.cwd,
    branch         = EXCLUDED.branch,
    model          = EXCLUDED.model,
    alias          = EXCLUDED.alias,
    last_seen      = EXCLUDED.last_seen,
    last_heartbeat = EXCLUDED.last_heartbeat`

// Upsert write-throughs a roster entry. Durable identities (fixed/spawned) conflict
// on (workspace_id, alias) so a restart with a new instance_id refreshes the same
// row; transient sessions conflict on instance_id. created_at keeps its default.
func (r *PgSessionPresenceRepo) Upsert(ctx context.Context, e appregistry.RosterEntry) error {
	conflict := "ON CONFLICT (instance_id)"
	if durableKind(e) {
		conflict = "ON CONFLICT (workspace_id, alias) WHERE kind IN ('fixed','spawned') AND workspace_id <> '' AND alias <> ''"
	}
	q := presenceInsert + "\n" + conflict + presenceUpdate
	if _, err := r.pool.Exec(ctx, q,
		e.InstanceID, e.SessionID, e.WorkspaceID, e.Kind, e.Client, e.Cwd, e.Branch, e.Model, e.Alias, e.LastSeen, e.LastHeartbeat,
	); err != nil {
		return fmt.Errorf("agent_presence: upsert %q: %w", e.InstanceID, err)
	}
	return nil
}

// Delete removes a presence row (clean Deregister on Stop/SessionEnd).
func (r *PgSessionPresenceRepo) Delete(ctx context.Context, instanceID string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM agent_presence WHERE instance_id = $1`, instanceID); err != nil {
		return fmt.Errorf("agent_presence: delete %q: %w", instanceID, err)
	}
	return nil
}

// LoadAll returns every persisted presence row — used to hydrate the in-memory cache
// on ukar-core boot. TTL/liveness filtering stays in the roster (lazy expiry).
func (r *PgSessionPresenceRepo) LoadAll(ctx context.Context) ([]appregistry.RosterEntry, error) {
	const q = `
SELECT instance_id, session_id, workspace_id, kind, client, cwd, branch, model, alias, last_seen, last_heartbeat
FROM agent_presence`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("agent_presence: loadall: %w", err)
	}
	defer rows.Close()
	var out []appregistry.RosterEntry
	for rows.Next() {
		var e appregistry.RosterEntry
		if err := rows.Scan(
			&e.InstanceID, &e.SessionID, &e.WorkspaceID, &e.Kind, &e.Client, &e.Cwd, &e.Branch, &e.Model, &e.Alias, &e.LastSeen, &e.LastHeartbeat,
		); err != nil {
			return nil, fmt.Errorf("agent_presence: scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
