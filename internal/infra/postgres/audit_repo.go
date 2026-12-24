package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.AuditRepo = (*PgAuditRepo)(nil)

// PgAuditRepo implements AuditRepo using pgx. It is append-only by design
// and the underlying table enforces REVOKE UPDATE/DELETE/TRUNCATE.
type PgAuditRepo struct{ pool *pgxpool.Pool }

// NewPgAuditRepo returns a PgAuditRepo backed by pool.
func NewPgAuditRepo(pool *pgxpool.Pool) *PgAuditRepo {
	return &PgAuditRepo{pool: pool}
}

// Pool exposes the underlying connection pool (used in integration tests).
func (r *PgAuditRepo) Pool() *pgxpool.Pool { return r.pool }

var sensitiveKeyRE = regexp.MustCompile(`(?i)(token|secret|key|auth)`)

// maskPayload replaces values of sensitive keys with "***".
func maskPayload(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return raw
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		if sensitiveKeyRE.MatchString(k) {
			out[k] = "***"
		} else {
			out[k] = v
		}
	}
	return out
}

// Append inserts an AuditEntry. Sensitive payload keys are masked before INSERT.
func (r *PgAuditRepo) Append(ctx context.Context, e agentregistry.AuditEntry) error {
	masked := maskPayload(e.Payload)
	payloadJSON, err := json.Marshal(masked)
	if err != nil {
		return fmt.Errorf("audit: marshal payload: %w", err)
	}

	const q = `
INSERT INTO agent_audit_log
    (event_type, agent_id, instance_id, handoff_id, payload, occurred_at)
VALUES ($1, $2, $3, $4, $5, $6)`

	agentID := nullableText(string(e.AgentID))
	instanceID := nullableText(e.InstanceID)
	handoffID := nullableText(e.HandoffID)

	_, err = r.pool.Exec(ctx, q,
		e.EventType,
		agentID,
		instanceID,
		handoffID,
		payloadJSON,
		e.OccurredAt,
	)
	if err != nil {
		return fmt.Errorf("audit: append %q: %w", e.EventType, err)
	}
	return nil
}

// ListByAgent returns up to limit entries for the given agent, newest first.
func (r *PgAuditRepo) ListByAgent(ctx context.Context, agentID agentregistry.AgentProfileID, limit int) ([]agentregistry.AuditEntry, error) {
	const q = `
SELECT id, event_type, agent_id, instance_id, handoff_id, payload, occurred_at
FROM agent_audit_log
WHERE agent_id = $1
ORDER BY occurred_at DESC
LIMIT $2`

	rows, err := r.pool.Query(ctx, q, string(agentID), limit)
	if err != nil {
		return nil, fmt.Errorf("audit: list by agent %q: %w", agentID, err)
	}
	return collectEntries(rows)
}

// ListByEvent returns up to limit entries for the given event type, newest first.
func (r *PgAuditRepo) ListByEvent(ctx context.Context, eventType string, limit int) ([]agentregistry.AuditEntry, error) {
	const q = `
SELECT id, event_type, agent_id, instance_id, handoff_id, payload, occurred_at
FROM agent_audit_log
WHERE event_type = $1
ORDER BY occurred_at DESC
LIMIT $2`

	rows, err := r.pool.Query(ctx, q, eventType, limit)
	if err != nil {
		return nil, fmt.Errorf("audit: list by event %q: %w", eventType, err)
	}
	return collectEntries(rows)
}

// ── helpers ──────────────────────────────────────────────────────────────────

// nullableText converts an empty string to nil so pgx stores NULL.
func nullableText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type pgxRows interface {
	Next() bool
	Scan(dest ...any) error
	Close()
	Err() error
}

func collectEntries(rows pgxRows) ([]agentregistry.AuditEntry, error) {
	defer rows.Close()
	var out []agentregistry.AuditEntry
	for rows.Next() {
		var (
			e          agentregistry.AuditEntry
			id         string
			agentID    *string
			instanceID *string
			handoffID  *string
			rawPayload []byte
		)
		if err := rows.Scan(&id, &e.EventType, &agentID, &instanceID, &handoffID, &rawPayload, &e.OccurredAt); err != nil {
			return nil, fmt.Errorf("audit: scan row: %w", err)
		}
		e.ID = id
		if agentID != nil {
			e.AgentID = agentregistry.AgentProfileID(*agentID)
		}
		if instanceID != nil {
			e.InstanceID = *instanceID
		}
		if handoffID != nil {
			e.HandoffID = *handoffID
		}
		if len(rawPayload) > 0 {
			if err := json.Unmarshal(rawPayload, &e.Payload); err != nil {
				return nil, fmt.Errorf("audit: unmarshal payload: %w", err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
