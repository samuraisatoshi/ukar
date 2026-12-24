package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.InboxPort = (*PgAgentInboxRepo)(nil)

// PgAgentInboxRepo implements agentregistry.InboxPort using pgx (CD-753).
type PgAgentInboxRepo struct{ pool *pgxpool.Pool }

// NewPgAgentInboxRepo returns a PgAgentInboxRepo backed by pool.
func NewPgAgentInboxRepo(pool *pgxpool.Pool) *PgAgentInboxRepo { return &PgAgentInboxRepo{pool: pool} }

// Append persists an unacked message for instanceID. envelopeJSON may be nil (CD-907).
func (r *PgAgentInboxRepo) Append(ctx context.Context, instanceID agentregistry.InstanceID, seq uint64, payload string, envelopeJSON []byte) error {
	const q = `INSERT INTO agent_inbox (id, instance_id, seq, payload, envelope_json) VALUES ($1,$2,$3,$4,$5)`
	var envArg *string
	if len(envelopeJSON) > 0 {
		s := string(envelopeJSON)
		envArg = &s
	}
	if _, err := r.pool.Exec(ctx, q, uuid.New().String(), string(instanceID), int64(seq), payload, envArg); err != nil {
		return fmt.Errorf("agent_inbox: append %q: %w", instanceID, err)
	}
	return nil
}

// CountPending returns the number of unacked messages for instanceID without
// consuming them (CD-1278 delivery ACK: a sender confirms consumption when this
// reaches 0). Non-destructive — no acked_at write.
func (r *PgAgentInboxRepo) CountPending(ctx context.Context, instanceID agentregistry.InstanceID) (int, error) {
	const q = `SELECT count(*) FROM agent_inbox WHERE instance_id = $1 AND acked_at IS NULL`
	var n int
	if err := r.pool.QueryRow(ctx, q, string(instanceID)).Scan(&n); err != nil {
		return 0, fmt.Errorf("agent_inbox: count pending %q: %w", instanceID, err)
	}
	return n, nil
}

// DrainPending atomically marks the instance's unacked messages acked and returns
// them in seq order. FOR UPDATE SKIP LOCKED + RETURNING guarantees concurrent
// drains never return the same message twice (Atomic-drain, FS-CD753).
func (r *PgAgentInboxRepo) DrainPending(ctx context.Context, instanceID agentregistry.InstanceID) ([]agentregistry.InboxMessage, error) {
	const q = `
WITH pending AS (
    SELECT id FROM agent_inbox
    WHERE instance_id = $1 AND acked_at IS NULL
    ORDER BY seq
    FOR UPDATE SKIP LOCKED
)
UPDATE agent_inbox a SET acked_at = now()
FROM pending WHERE a.id = pending.id
RETURNING a.id, a.seq, a.payload, a.sender, a.envelope_json, a.created_at`
	rows, err := r.pool.Query(ctx, q, string(instanceID))
	if err != nil {
		return nil, fmt.Errorf("agent_inbox: drain %q: %w", instanceID, err)
	}
	defer rows.Close()
	var out []agentregistry.InboxMessage
	for rows.Next() {
		var m agentregistry.InboxMessage
		var envJSON *string
		if err := rows.Scan(&m.ID, &m.Seq, &m.Payload, &m.Sender, &envJSON, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("agent_inbox: scan: %w", err)
		}
		if envJSON != nil {
			m.Envelope = []byte(*envJSON)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
