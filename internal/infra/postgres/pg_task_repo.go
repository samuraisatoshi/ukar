package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.TaskRepository = (*PgTaskRepo)(nil)

// PgTaskRepo implements TaskRepository using pgx.
type PgTaskRepo struct{ pool *pgxpool.Pool }

// NewPgTaskRepo returns a PgTaskRepo backed by pool.
func NewPgTaskRepo(pool *pgxpool.Pool) *PgTaskRepo {
	return &PgTaskRepo{pool: pool}
}

// Save upserts an AgentTask, marshalling history and artifacts as JSONB.
func (r *PgTaskRepo) Save(ctx context.Context, t agentregistry.AgentTask) error {
	history, err := json.Marshal(t.History)
	if err != nil {
		return fmt.Errorf("task: marshal history: %w", err)
	}
	artifacts, err := json.Marshal(t.Artifacts)
	if err != nil {
		return fmt.Errorf("task: marshal artifacts: %w", err)
	}

	const q = `
INSERT INTO agent_tasks
    (id, agent_id, instance_id, status, history, artifacts, error_msg, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (id) DO UPDATE SET
    instance_id = EXCLUDED.instance_id,
    status      = EXCLUDED.status,
    history     = EXCLUDED.history,
    artifacts   = EXCLUDED.artifacts,
    error_msg   = EXCLUDED.error_msg,
    updated_at  = EXCLUDED.updated_at`

	_, err = r.pool.Exec(ctx, q,
		string(t.ID),
		string(t.AgentID),
		nullableTaskInstanceID(t.InstanceID),
		string(t.Status),
		history,
		artifacts,
		nullableString(t.ErrorMsg),
		t.CreatedAt,
		t.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("task: save %q: %w", t.ID, err)
	}
	return nil
}

// FindByID returns an AgentTask by ID.
func (r *PgTaskRepo) FindByID(ctx context.Context, id agentregistry.TaskID) (agentregistry.AgentTask, error) {
	const q = `
SELECT id, agent_id, instance_id, status, history, artifacts, error_msg, created_at, updated_at
FROM agent_tasks WHERE id = $1`

	row := r.pool.QueryRow(ctx, q, string(id))
	t, err := scanTask(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentregistry.AgentTask{}, agentregistry.ErrTaskNotFound
	}
	if err != nil {
		return agentregistry.AgentTask{}, fmt.Errorf("task: find %q: %w", id, err)
	}
	return t, nil
}

// ListByAgent returns all tasks for an agent, optionally filtered by status.
func (r *PgTaskRepo) ListByAgent(ctx context.Context, agentID agentregistry.AgentProfileID, status *agentregistry.TaskStatus) ([]agentregistry.AgentTask, error) {
	const baseQ = `
SELECT id, agent_id, instance_id, status, history, artifacts, error_msg, created_at, updated_at
FROM agent_tasks WHERE agent_id = $1`

	var (
		rows pgx.Rows
		err  error
	)
	if status == nil {
		rows, err = r.pool.Query(ctx, baseQ+" ORDER BY created_at DESC", string(agentID))
	} else {
		rows, err = r.pool.Query(ctx, baseQ+" AND status = $2 ORDER BY created_at DESC", string(agentID), string(*status))
	}
	if err != nil {
		return nil, fmt.Errorf("task: list by agent %q: %w", agentID, err)
	}
	return collectTasks(rows)
}

// Delete removes an AgentTask by ID.
func (r *PgTaskRepo) Delete(ctx context.Context, id agentregistry.TaskID) error {
	_, err := r.pool.Exec(ctx, "DELETE FROM agent_tasks WHERE id = $1", string(id))
	if err != nil {
		return fmt.Errorf("task: delete %q: %w", id, err)
	}
	return nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func nullableTaskInstanceID(id agentregistry.InstanceID) *string {
	if id == "" {
		return nil
	}
	s := string(id)
	return &s
}

func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func scanTask(row pgxScanner) (agentregistry.AgentTask, error) {
	var (
		t           agentregistry.AgentTask
		id          string
		agentID     string
		instanceID  *string
		status      string
		rawHistory  []byte
		rawArtifacts []byte
		errorMsg    *string
	)
	err := row.Scan(
		&id, &agentID, &instanceID, &status,
		&rawHistory, &rawArtifacts, &errorMsg,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return agentregistry.AgentTask{}, err
	}
	t.ID = agentregistry.TaskID(id)
	t.AgentID = agentregistry.AgentProfileID(agentID)
	t.Status = agentregistry.TaskStatus(status)
	if instanceID != nil {
		t.InstanceID = agentregistry.InstanceID(*instanceID)
	}
	if errorMsg != nil {
		t.ErrorMsg = *errorMsg
	}
	if len(rawHistory) > 0 {
		if err := json.Unmarshal(rawHistory, &t.History); err != nil {
			return agentregistry.AgentTask{}, fmt.Errorf("task: unmarshal history: %w", err)
		}
	}
	if len(rawArtifacts) > 0 {
		if err := json.Unmarshal(rawArtifacts, &t.Artifacts); err != nil {
			return agentregistry.AgentTask{}, fmt.Errorf("task: unmarshal artifacts: %w", err)
		}
	}
	return t, nil
}

func collectTasks(rows pgx.Rows) ([]agentregistry.AgentTask, error) {
	defer rows.Close()
	var out []agentregistry.AgentTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("task: scan: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
