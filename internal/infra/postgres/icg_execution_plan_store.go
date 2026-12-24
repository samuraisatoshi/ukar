package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5"
)

// CreateExecutionPlan inserts a new plan at version 1. Callers are
// responsible for choosing a deterministic id (icg.ExecutionPlanID).
func (s *PgICGStore) CreateExecutionPlan(ctx context.Context, plan icg.ExecutionPlan) error {
	entityRefs, relationRefs, policyRefs, err := marshalPlanRefs(plan)
	if err != nil {
		return err
	}

	const q = `
INSERT INTO icg_execution_plans (id, workspace_id, scope, env, status, version, entity_refs, relation_refs, policy_refs)
VALUES ($1, $2, $3, $4, $5, 1, $6, $7, $8)`
	if _, err := s.q.Exec(ctx, q, plan.ID, plan.WorkspaceID, plan.Scope, plan.Env, string(plan.Status), entityRefs, relationRefs, policyRefs); err != nil {
		return fmt.Errorf("icg execution plan store: create: %w", err)
	}
	return nil
}

// GetExecutionPlan returns the current persisted state of plan id within
// workspaceID, or icg.ErrPlanNotFound.
func (s *PgICGStore) GetExecutionPlan(ctx context.Context, workspaceID, id string) (icg.ExecutionPlan, error) {
	const q = `
SELECT id, workspace_id, scope, env, status, version, entity_refs, relation_refs, policy_refs, created_at, updated_at
FROM icg_execution_plans WHERE workspace_id = $1 AND id = $2`

	var plan icg.ExecutionPlan
	var status string
	var entityRefs, relationRefs, policyRefs []byte
	row := s.q.QueryRow(ctx, q, workspaceID, id)
	err := row.Scan(&plan.ID, &plan.WorkspaceID, &plan.Scope, &plan.Env, &status, &plan.Version,
		&entityRefs, &relationRefs, &policyRefs, &plan.CreatedAt, &plan.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return icg.ExecutionPlan{}, icg.ErrPlanNotFound
	}
	if err != nil {
		return icg.ExecutionPlan{}, fmt.Errorf("icg execution plan store: get: %w", err)
	}
	plan.Status = icg.PlanStatus(status)
	if err := unmarshalPlanRefs(&plan, entityRefs, relationRefs, policyRefs); err != nil {
		return icg.ExecutionPlan{}, err
	}
	return plan, nil
}

// SaveExecutionPlan persists plan with optimistic concurrency control: the
// UPDATE only takes effect when the stored row's version still matches
// expectedVersion. Zero rows affected is disambiguated into ErrPlanNotFound
// (row is gone) vs ErrPlanVersionConflict (someone else moved it first).
func (s *PgICGStore) SaveExecutionPlan(ctx context.Context, plan icg.ExecutionPlan, expectedVersion int) error {
	entityRefs, relationRefs, policyRefs, err := marshalPlanRefs(plan)
	if err != nil {
		return err
	}

	const q = `
UPDATE icg_execution_plans
SET status = $1, version = $2, entity_refs = $3, relation_refs = $4, policy_refs = $5, updated_at = NOW()
WHERE workspace_id = $6 AND id = $7 AND version = $8`
	tag, err := s.q.Exec(ctx, q, string(plan.Status), plan.Version, entityRefs, relationRefs, policyRefs, plan.WorkspaceID, plan.ID, expectedVersion)
	if err != nil {
		return fmt.Errorf("icg execution plan store: save: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, getErr := s.GetExecutionPlan(ctx, plan.WorkspaceID, plan.ID); errors.Is(getErr, icg.ErrPlanNotFound) {
			return icg.ErrPlanNotFound
		}
		return icg.ErrPlanVersionConflict
	}
	return nil
}

// ListActiveExecutionPlans returns every plan in workspaceID with status
// validated, approved, or compiled — the working set subject to staleness
// invalidation.
func (s *PgICGStore) ListActiveExecutionPlans(ctx context.Context, workspaceID string) ([]icg.ExecutionPlan, error) {
	const q = `
SELECT id, workspace_id, scope, env, status, version, entity_refs, relation_refs, policy_refs, created_at, updated_at
FROM icg_execution_plans WHERE workspace_id = $1 AND status IN ('validated', 'approved', 'compiled')`

	rows, err := s.q.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("icg execution plan store: list active: %w", err)
	}
	defer rows.Close()

	var plans []icg.ExecutionPlan
	for rows.Next() {
		var plan icg.ExecutionPlan
		var status string
		var entityRefs, relationRefs, policyRefs []byte
		if err := rows.Scan(&plan.ID, &plan.WorkspaceID, &plan.Scope, &plan.Env, &status, &plan.Version,
			&entityRefs, &relationRefs, &policyRefs, &plan.CreatedAt, &plan.UpdatedAt); err != nil {
			return nil, fmt.Errorf("icg execution plan store: scan active row: %w", err)
		}
		plan.Status = icg.PlanStatus(status)
		if err := unmarshalPlanRefs(&plan, entityRefs, relationRefs, policyRefs); err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

// ListExecutionPlanWorkspaces returns every distinct workspace_id that owns
// at least one execution plan (CD-ICG-WORKSPACE-ID-MANDATORY policy-change
// invalidation — see icg.Store's doc comment for why this can't just reuse
// ListEnvWorkspaces).
func (s *PgICGStore) ListExecutionPlanWorkspaces(ctx context.Context) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT DISTINCT workspace_id FROM icg_execution_plans`)
	if err != nil {
		return nil, fmt.Errorf("icg execution plan store: list workspaces: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var ws string
		if err := rows.Scan(&ws); err != nil {
			return nil, fmt.Errorf("icg execution plan store: scan workspace: %w", err)
		}
		out = append(out, ws)
	}
	return out, rows.Err()
}

func marshalPlanRefs(plan icg.ExecutionPlan) (entityRefs, relationRefs, policyRefs []byte, err error) {
	if entityRefs, err = json.Marshal(plan.EntityRefs); err != nil {
		return nil, nil, nil, fmt.Errorf("icg execution plan store: marshal entity_refs: %w", err)
	}
	if relationRefs, err = json.Marshal(plan.RelationRefs); err != nil {
		return nil, nil, nil, fmt.Errorf("icg execution plan store: marshal relation_refs: %w", err)
	}
	if policyRefs, err = json.Marshal(plan.PolicyRefs); err != nil {
		return nil, nil, nil, fmt.Errorf("icg execution plan store: marshal policy_refs: %w", err)
	}
	return entityRefs, relationRefs, policyRefs, nil
}

func unmarshalPlanRefs(plan *icg.ExecutionPlan, entityRefs, relationRefs, policyRefs []byte) error {
	if err := json.Unmarshal(entityRefs, &plan.EntityRefs); err != nil {
		return fmt.Errorf("icg execution plan store: unmarshal entity_refs: %w", err)
	}
	if err := json.Unmarshal(relationRefs, &plan.RelationRefs); err != nil {
		return fmt.Errorf("icg execution plan store: unmarshal relation_refs: %w", err)
	}
	if err := json.Unmarshal(policyRefs, &plan.PolicyRefs); err != nil {
		return fmt.Errorf("icg execution plan store: unmarshal policy_refs: %w", err)
	}
	return nil
}
