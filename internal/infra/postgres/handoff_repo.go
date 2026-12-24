package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.HandoffRepo = (*PgHandoffRepo)(nil)

// PgHandoffRepo implements HandoffRepo using pgx.
type PgHandoffRepo struct{ pool *pgxpool.Pool }

// NewPgHandoffRepo returns a PgHandoffRepo backed by pool.
func NewPgHandoffRepo(pool *pgxpool.Pool) *PgHandoffRepo {
	return &PgHandoffRepo{pool: pool}
}

// Save upserts a HandoffRequest.
func (r *PgHandoffRepo) Save(ctx context.Context, h agentregistry.HandoffRequest) error {
	snapshot, err := json.Marshal(h.ContextSnapshot)
	if err != nil {
		return fmt.Errorf("handoff: marshal context_snapshot: %w", err)
	}
	const q = `
INSERT INTO agent_handoffs
    (id, work_item_id, source_agent_id, target_instance_id, instructions,
     context_snapshot, retry_count, status, sent_at, ack_deadline, acked_at, completed_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
ON CONFLICT (id) DO UPDATE SET
    status        = EXCLUDED.status,
    retry_count   = EXCLUDED.retry_count,
    ack_deadline  = EXCLUDED.ack_deadline,
    acked_at      = EXCLUDED.acked_at,
    completed_at  = EXCLUDED.completed_at`

	_, err = r.pool.Exec(ctx, q,
		string(h.ID),
		h.WorkItemID,
		nullableText(string(h.SourceAgentID)),
		string(h.TargetInstanceID),
		h.Instructions,
		snapshot,
		h.RetryCount,
		string(h.Status),
		h.SentAt,
		h.AckDeadline,
		nullableTime(h.AckedAt),
		nullableTime(h.CompletedAt),
	)
	if err != nil {
		return fmt.Errorf("handoff: save %q: %w", h.ID, err)
	}
	return nil
}

// FindByID returns a HandoffRequest by ID.
func (r *PgHandoffRepo) FindByID(ctx context.Context, id agentregistry.HandoffID) (agentregistry.HandoffRequest, error) {
	const q = `
SELECT id, work_item_id, source_agent_id, target_instance_id, instructions,
       context_snapshot, retry_count, status, sent_at, ack_deadline, acked_at, completed_at
FROM agent_handoffs WHERE id = $1`

	row := r.pool.QueryRow(ctx, q, string(id))
	h, err := scanHandoff(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentregistry.HandoffRequest{}, agentregistry.ErrHandoffNotFound
	}
	if err != nil {
		return agentregistry.HandoffRequest{}, fmt.Errorf("handoff: find %q: %w", id, err)
	}
	return h, nil
}

// FindPendingTimedOut returns pending/acknowledged handoffs with ack_deadline < now.
func (r *PgHandoffRepo) FindPendingTimedOut(ctx context.Context, now time.Time) ([]agentregistry.HandoffRequest, error) {
	const q = `
SELECT id, work_item_id, source_agent_id, target_instance_id, instructions,
       context_snapshot, retry_count, status, sent_at, ack_deadline, acked_at, completed_at
FROM agent_handoffs
WHERE status IN ('pending','acknowledged') AND ack_deadline < $1
ORDER BY ack_deadline ASC`

	rows, err := r.pool.Query(ctx, q, now)
	if err != nil {
		return nil, fmt.Errorf("handoff: find timed out: %w", err)
	}
	return collectHandoffs(rows)
}

// MarkTimedOut conditionally transitions a handoff to timeout — only rows
// still in pending/acknowledged are affected, so a concurrent Ack/Complete
// racing with the sweep's SELECT is never overwritten by this call.
func (r *PgHandoffRepo) MarkTimedOut(ctx context.Context, id agentregistry.HandoffID) (bool, error) {
	const q = `
UPDATE agent_handoffs SET status = 'timeout'
WHERE id = $1 AND status IN ('pending','acknowledged')`

	tag, err := r.pool.Exec(ctx, q, string(id))
	if err != nil {
		return false, fmt.Errorf("handoff: mark timed out %q: %w", id, err)
	}
	return tag.RowsAffected() > 0, nil
}

// FindByWorkItem returns all handoffs for a work item.
func (r *PgHandoffRepo) FindByWorkItem(ctx context.Context, workItemID string) ([]agentregistry.HandoffRequest, error) {
	const q = `
SELECT id, work_item_id, source_agent_id, target_instance_id, instructions,
       context_snapshot, retry_count, status, sent_at, ack_deadline, acked_at, completed_at
FROM agent_handoffs WHERE work_item_id = $1 ORDER BY sent_at`

	rows, err := r.pool.Query(ctx, q, workItemID)
	if err != nil {
		return nil, fmt.Errorf("handoff: find by work item %q: %w", workItemID, err)
	}
	return collectHandoffs(rows)
}

// FindByTargetInstance returns all handoffs targeting a specific instance.
func (r *PgHandoffRepo) FindByTargetInstance(ctx context.Context, instanceID agentregistry.InstanceID) ([]agentregistry.HandoffRequest, error) {
	const q = `
SELECT id, work_item_id, source_agent_id, target_instance_id, instructions,
       context_snapshot, retry_count, status, sent_at, ack_deadline, acked_at, completed_at
FROM agent_handoffs WHERE target_instance_id = $1 ORDER BY sent_at`

	rows, err := r.pool.Query(ctx, q, string(instanceID))
	if err != nil {
		return nil, fmt.Errorf("handoff: find by instance %q: %w", instanceID, err)
	}
	return collectHandoffs(rows)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func nullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func scanHandoff(row pgxScanner) (agentregistry.HandoffRequest, error) {
	var (
		h                agentregistry.HandoffRequest
		id               string
		sourceAgentID    *string
		targetInstanceID string
		status           string
		rawSnapshot      []byte
		ackedAt          *time.Time
		completedAt      *time.Time
	)
	err := row.Scan(
		&id, &h.WorkItemID, &sourceAgentID, &targetInstanceID,
		&h.Instructions, &rawSnapshot, &h.RetryCount, &status,
		&h.SentAt, &h.AckDeadline, &ackedAt, &completedAt,
	)
	if err != nil {
		return agentregistry.HandoffRequest{}, err
	}
	h.ID = agentregistry.HandoffID(id)
	h.TargetInstanceID = agentregistry.InstanceID(targetInstanceID)
	h.Status = agentregistry.HandoffStatus(status)
	if sourceAgentID != nil {
		h.SourceAgentID = agentregistry.AgentProfileID(*sourceAgentID)
	}
	if ackedAt != nil {
		h.AckedAt = *ackedAt
	}
	if completedAt != nil {
		h.CompletedAt = *completedAt
	}
	if len(rawSnapshot) > 0 {
		if err := json.Unmarshal(rawSnapshot, &h.ContextSnapshot); err != nil {
			return agentregistry.HandoffRequest{}, fmt.Errorf("handoff: unmarshal context_snapshot: %w", err)
		}
	}
	return h, nil
}

func collectHandoffs(rows pgx.Rows) ([]agentregistry.HandoffRequest, error) {
	defer rows.Close()
	var out []agentregistry.HandoffRequest
	for rows.Next() {
		h, err := scanHandoff(rows)
		if err != nil {
			return nil, fmt.Errorf("handoff: scan: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
